const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const test = require("node:test");
const ts = require("typescript");

const source = fs.readFileSync(path.join(__dirname, "../lib/api.ts"), "utf8");
// ES2022 keeps `class ApiError extends Error` native, so instanceof behaves as it does in Next.
const result = ts.transpileModule(source, {
  compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
});

let responses = [];
let tokens = { access: "access-token" };
const requested = [];
const sent = [];
const persisted = [];
const logged = [];
const context = {
  exports: {},
  process: { env: {} },
  require: (id) => {
    assert.equal(id, "./session");
    return { getTokens: async () => tokens, setTokens: async (value) => persisted.push(value) };
  },
  fetch: async (url, init) => {
    requested.push(new URL(url).pathname);
    sent.push(init);
    const next = responses.shift();
    if (next instanceof Error) throw next;
    return next;
  },
  Response,
  AbortSignal,
  DOMException,
  console: { error: (...args) => logged.push(args.join(" ")) },
};
vm.runInNewContext(result.outputText, context);
const { api, safe } = context.exports;

function reply(status, body) {
  responses = [new Response(body, { status, headers: { "Content-Type": "application/json" } })];
  requested.length = 0;
  sent.length = 0;
  persisted.length = 0;
  tokens = { access: "access-token" };
  logged.length = 0;
}

test("an empty list sent as null is an empty list, not a failed request", async () => {
  for (const name of ["orgs", "apiKeys", "subdomains", "domains", "tunnels", "plans"]) {
    reply(200, "null\n");
    const list = await safe(api[name]());
    assert.ok(Array.isArray(list), `${name} returned ${JSON.stringify(list)}`);
    assert.equal(list.length, 0, name);
    assert.deepEqual(logged, [], name);
  }
});

test("a list with items comes through unchanged", async () => {
  reply(200, JSON.stringify([{ id: "dom_1", domain: "example.com" }]));
  assert.equal(JSON.stringify(await api.domains()), '[{"id":"dom_1","domain":"example.com"}]');
  assert.deepEqual(requested, ["/v1/domains"]);
});

test("a failed request still resolves to null, and the reason is logged", async () => {
  reply(500, JSON.stringify({ error: "database is unavailable" }));
  assert.equal(await safe(api.domains()), null);
  assert.equal(logged.length, 1);
  assert.match(logged[0], /500 database is unavailable/);

  reply(200, "");
  responses = [new TypeError("fetch failed")];
  assert.equal(await safe(api.subdomains()), null);
  assert.match(logged[0], /503 Can't reach the trqsh API/);
});

test("an expired session resolves to null without a log line", async () => {
  reply(401, JSON.stringify({ error: "unauthorized" }));
  assert.equal(await safe(api.domains()), null);
  assert.deepEqual(logged, []);
});

test("device approval renews an expired access token and retries with the same code", async () => {
  reply(401, JSON.stringify({ error: "unauthorized" }));
  tokens = { access: "old-access", refresh: "valid-refresh" };
  responses.push(
    Response.json({ access_token: "new-access", refresh_token: "new-refresh", expires_in: 900 }),
    Response.json({ status: "approved" }),
  );
  assert.equal((await api.approveDevice("ABCD-EFGH")).status, "approved");
  assert.deepEqual(requested, ["/v1/auth/device/approve", "/v1/auth/refresh", "/v1/auth/device/approve"]);
  assert.equal(sent[2].headers.Authorization, "Bearer new-access");
  assert.equal(sent[2].body, sent[0].body);
  assert.equal(persisted.length, 1);
});

test("a rejected refresh token remains unauthorized without retrying approval", async () => {
  reply(401, JSON.stringify({ error: "unauthorized" }));
  tokens.refresh = "revoked-refresh";
  responses.push(Response.json({ error: "invalid refresh token" }, { status: 401 }));
  await assert.rejects(api.approveDevice("ABCD-EFGH"), (error) => error.status === 401);
  assert.equal(requested.length, 2);
  assert.equal(persisted.length, 0);
});

test("refresh outages and rate limits do not become authentication failures", async () => {
  for (const failure of [
    Response.json({ error: "unavailable" }, { status: 503 }),
    Response.json({ error: "too many requests" }, { status: 429 }),
    new TypeError("fetch failed"),
  ]) {
    reply(401, JSON.stringify({ error: "unauthorized" }));
    tokens.refresh = "valid-refresh";
    responses.push(failure);
    const status = failure instanceof Response ? failure.status : 503;
    await assert.rejects(api.approveDevice("ABCD-EFGH"), (error) => error.status === status);
    assert.equal(persisted.length, 0);
    assert.equal(requested.length, 2);
  }
});

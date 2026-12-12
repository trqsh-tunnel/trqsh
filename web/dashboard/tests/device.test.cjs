const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");
const test = require("node:test");
const ts = require("typescript");

function load(relative, modules) {
  const source = fs.readFileSync(path.join(__dirname, relative), "utf8");
  const result = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, jsx: ts.JsxEmit.ReactJSX },
  });
  const context = { exports: {}, FormData, process: { env: {} }, require: (id) => {
    assert.ok(id in modules, `Unexpected import: ${id}`);
    return modules[id];
  } };
  vm.runInNewContext(result.outputText, context);
  return context.exports;
}

class ApiError extends Error {
  constructor(status, message) { super(message); this.status = status; }
}
const isUnauthorized = (error) => error instanceof ApiError && error.status === 401;

function approval(failure) {
  const calls = [];
  let cleared = 0;
  const { approveDeviceAction } = load("../app/device/actions.ts", {
    "@/lib/api": { ApiError, isUnauthorized, api: { approveDevice: async (code) => {
      calls.push(code);
      if (failure) throw failure;
    } } },
    "@/lib/action-result": { errorMessage: (error) => error.message },
    "@/lib/session": { clearTokens: async () => { cleared++; } },
    "@/lib/paths": { dashboardPath: (value) => `/dashboard${value}` },
  });
  return {
    calls,
    cleared: () => cleared,
    submit: (code) => { const data = new FormData(); data.set("user_code", code); return approveDeviceAction({}, data); },
  };
}

test("approval recovers an expired session without losing the entered code", async () => {
  const action = approval(new ApiError(401, "unauthorized"));
  const result = await action.submit(" abcd-efgh ");
  assert.equal(action.cleared(), 1);
  assert.match(result.error, /session expired/i);
  const login = new URL(result.signInUrl, "https://app.example.test");
  assert.equal(login.pathname, "/dashboard/login");
  assert.equal(login.searchParams.get("error"), "expired");
  assert.equal(login.searchParams.get("next"), "/device?code=ABCD-EFGH");
  assert.deepEqual(action.calls, ["ABCD-EFGH"]);
});

test("invalid codes and temporary failures do not clear the user's session", async () => {
  for (const failure of [new ApiError(400, "invalid_device_code"), new ApiError(503, "Please try again")]) {
    const action = approval(failure);
    const result = await action.submit("ABCD-EFGH");
    assert.equal(action.cleared(), 0);
    assert.equal(result.signInUrl, undefined);
    assert.ok(result.error);
    assert.notEqual(result.error, "invalid_device_code");
  }
});

test("successful approval requires a submitted code", async () => {
  const action = approval();
  assert.ok((await action.submit(" ")).error);
  assert.equal(action.calls.length, 0);
  assert.equal((await action.submit("abcd-efgh")).ok, true);
  assert.deepEqual(action.calls, ["ABCD-EFGH"]);
});

function page(tokens, failure) {
  let checked = 0;
  const jsx = (type, props) => ({ type, props });
  const { default: DevicePage } = load("../app/device/page.tsx", {
    "react/jsx-runtime": { jsx, jsxs: jsx },
    "lucide-react": { ArrowRight: "arrow", Github: "github", MonitorSmartphone: "device" },
    "@/lib/api": { isUnauthorized, getOAuthProviders: async () => ["github"], api: { account: async () => {
      checked++;
      if (failure) throw failure;
      return { user: { id: "sample" } };
    } } },
    "@/lib/session": { getTokens: async () => tokens },
    "@/lib/paths": { dashboardPath: (value) => value },
    "@/components/logo": { Logo: "wordmark" },
    "@/components/theme-toggle": { ThemeToggle: "theme" },
    "@/components/ui/button": { buttonVariants: () => "button" },
    "./device-approve": { DeviceApprove: "approval-form" },
  });
  return { render: () => DevicePage({ searchParams: Promise.resolve({ code: "ABCD-EFGH" }) }), checked: () => checked };
}

function nodes(tree) {
  if (Array.isArray(tree)) return tree.flatMap(nodes);
  if (!tree || typeof tree !== "object") return [];
  return [tree, ...nodes(tree.props?.children)];
}

test("stale cookies show sign-in instead of an unusable approval form", async () => {
  const view = page({ refresh: "revoked-refresh" }, new ApiError(401, "unauthorized"));
  const rendered = nodes(await view.render());
  assert.equal(view.checked(), 1);
  assert.equal(rendered.some((node) => node.type === "approval-form"), false);
  const oauth = rendered.find((node) => node.type === "a" && node.props.href.includes("/oauth/github"));
  const destination = new URL(oauth.props.href, "https://app.example.test").searchParams.get("next");
  assert.equal(destination, "/device?code=ABCD-EFGH");
  assert.ok(rendered.some((node) => String(node.props.children).includes("Your session expired.")));
});

test("validated sessions can approve, while signed-out visitors are not sent to the API", async () => {
  const signedIn = page({ refresh: "valid-refresh" });
  assert.ok(nodes(await signedIn.render()).some((node) => node.type === "approval-form"));
  assert.equal(signedIn.checked(), 1);
  const signedOut = page({});
  assert.equal(nodes(await signedOut.render()).some((node) => node.type === "approval-form"), false);
  assert.equal(signedOut.checked(), 0);
});

test("an account API outage does not masquerade as an expired session", async () => {
  await assert.rejects(page({ access: "valid-access" }, new ApiError(503, "unavailable")).render(), (error) => error.status === 503);
});

test("session recovery clears stale cookies and keeps only a safe return destination", async () => {
  // Use the real redirect sanitizer so a return path cannot change origin.
  const { safeDashboardNextPath } = load("../lib/paths.ts", {});
  let cleared = 0;
  class NextResponse {
    constructor(_body, init) { this.status = init.status; this.headers = new Headers(init.headers); }
  }
  const { GET } = load("../app/session/expired/route.ts", {
    "next/server": { NextResponse },
    "@/lib/session": { clearTokens: async () => { cleared++; } },
    "@/lib/paths": { safeDashboardNextPath, dashboardPath: (value) => `/dashboard${value}` },
  });
  for (const [next, expected] of [["/device?code=ABCD-EFGH", "/device?code=ABCD-EFGH"], ["//attacker.test", "/"], [null, null]]) {
    const url = new URL("https://app.example.test/session/expired");
    if (next) url.searchParams.set("next", next);
    const response = await GET({ nextUrl: url });
    const location = new URL(response.headers.get("Location"), url);
    assert.equal(response.status, 307);
    assert.equal(response.headers.get("Cache-Control"), "no-store");
    assert.equal(location.pathname, "/dashboard/login");
    assert.equal(location.searchParams.get("next"), expected);
  }
  assert.equal(cleared, 3);
});

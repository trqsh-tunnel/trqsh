import { createServer, request as proxyRequest } from "node:http";
import { connect } from "node:net";
import { fork } from "node:child_process";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

// Next's development runtime must be isolated for each app. Named pipes keep
// both private: the complete website exposes only one TCP port, 2001.
const port = Number(process.env.PORT || 2001);
const origin = `http://localhost:${port}`;
const env = { ...process.env, NODE_ENV: "development", PORT: String(port), NEXT_PUBLIC_TRQSH_DASHBOARD_BASE_PATH: "/dashboard", TRQSH_DASHBOARD_URL: `${origin}/dashboard`, NEXT_PUBLIC_TRQSH_SITE_URL: origin };
const socketFor = name => process.platform === "win32" ? `\\\\.\\pipe\\trqsh-${process.pid}-${name}` : path.join(tmpdir(), `trqsh-${process.pid}-${name}.sock`);
const sockets = { site: socketFor("site"), dashboard: socketFor("dashboard") };
const children = [];
process.on("exit", () => { for (const child of children) if (!child.killed) child.kill(); });
for (const [name, directory] of [["site", new URL("../", import.meta.url)], ["dashboard", new URL("../../dashboard/", import.meta.url)]]) {
  const child = fork(fileURLToPath(new URL("./dev-web-app.mjs", import.meta.url)), [fileURLToPath(directory), sockets[name]], { env, stdio: ["inherit", "inherit", "inherit", "ipc"] });
  children.push(child);
  await new Promise((resolve, reject) => { child.once("message", resolve); child.once("error", reject); child.once("exit", code => reject(new Error(`${name} stopped during startup (${code})`))); });
}
const destination = url => url === "/dashboard" || url?.startsWith("/dashboard/") || url?.startsWith("/dashboard?") ? sockets.dashboard : sockets.site;
const server = createServer((request, response) => {
  if (request.url === "/login" || request.url?.startsWith("/login?")) { response.writeHead(307, { Location: `/dashboard${request.url}` }); response.end(); return; }
  const upstream = proxyRequest({ socketPath: destination(request.url), path: request.url, method: request.method, headers: { ...request.headers, "x-forwarded-host": request.headers.host, "x-forwarded-proto": "http" } }, result => { response.writeHead(result.statusCode || 502, result.headers); result.pipe(response); });
  upstream.on("error", error => { console.error(error.message); if (!response.headersSent) response.writeHead(502); response.end("The page is starting. Please try again in a moment."); });
  request.on("aborted", () => upstream.destroy());
  request.pipe(upstream);
});
server.on("upgrade", (request, socket, head) => {
  const upstream = connect(destination(request.url), () => {
    upstream.write(`${request.method} ${request.url} HTTP/${request.httpVersion}\r\n${request.rawHeaders.reduce((lines, value, index, values) => index % 2 ? lines : `${lines}${value}: ${values[index + 1]}\r\n`, "")}\r\n`);
    if (head.length) upstream.write(head);
    upstream.pipe(socket); socket.pipe(upstream);
  });
  upstream.on("error", () => socket.destroy()); socket.on("error", () => upstream.destroy()); socket.on("close", () => upstream.destroy());
});
server.listen(port, "127.0.0.1", () => console.log(`Website: ${origin}\nSign in: ${origin}/dashboard/login\nOnly port ${port} is exposed. No Docker or API server is started.`));
server.on("error", error => { console.error(error.message); for (const child of children) child.kill(); process.exit(1); });
let stopping = false;
function stop() { if (stopping) return; stopping = true; server.close(); for (const child of children) child.kill(); process.exit(0); }
process.on("SIGINT", stop); process.on("SIGTERM", stop);
for (const child of children) child.on("exit", () => { if (!stopping) stop(); });

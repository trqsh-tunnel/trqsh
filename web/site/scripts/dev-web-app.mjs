import { createServer } from "node:http";
import { createRequire } from "node:module";
import path from "node:path";

const [directory, socketPath] = process.argv.slice(2);
process.chdir(directory);
const require = createRequire(path.join(directory, "package.json"));
const next = require("next");
const app = next({ dev: true, dir: directory, hostname: "localhost", port: Number(process.env.PORT || 2001) });
await app.prepare();
const handle = app.getRequestHandler();
const server = createServer((request, response) => handle(request, response));
server.on("upgrade", app.getUpgradeHandler());
server.listen(socketPath, () => process.send?.({ ready: true }));
async function stop() { server.close(); await app.close(); process.exit(0); }
process.on("SIGTERM", stop);
process.on("SIGINT", stop);

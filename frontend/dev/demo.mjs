import { createServer } from "vite";
import { mkdtemp, writeFile, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { randomUUID } from "node:crypto";
import { spawn, execFileSync } from "node:child_process";
import { createInterface } from "node:readline";
import { Readable } from "node:stream";
import { once } from "node:events";
import { upstream } from "./fixture.mjs";
const origin = "http://127.0.0.1:1430",
  profile = await mkdtemp(join(tmpdir(), "drive-ui-"));
await writeFile(
  join(profile, "runtime.json"),
  JSON.stringify({ origins: [origin], privateWorkspace: true }),
);
const bin =
  process.env.DRIVE_SIDECAR ||
  join(profile, process.platform === "win32" ? "sidecar.exe" : "sidecar");
if (!process.env.DRIVE_SIDECAR)
  execFileSync("go", ["build", "-o", bin, "./cmd/drive-sidecar"], {
    cwd: "../backend",
  });
const child = spawn(bin, ["-data", profile], {
  stdio: ["pipe", "pipe", "inherit"],
});
const boot = JSON.parse(
  (
    await createInterface({ input: child.stdout })
      [Symbol.asyncIterator]()
      .next()
  ).value,
);
const fake = process.env.DRIVE_REAL_HOST === "1" ? null : await upstream();
const authorization = "Bearer " + boot.token;
async function post(path, data) {
  const r = await fetch(boot.baseUrl + path, {
    method: "POST",
    headers: {
      authorization,
      "Content-Type": "application/json",
      "Idempotency-Key": randomUUID(),
    },
    body: JSON.stringify(data),
  });
  const out = await r.json();
  if (!r.ok) throw Error(path + JSON.stringify(out.error));
  return out.data;
}
if (fake) {
  const site = await post("/sites", {
    name: "示例空间",
    baseUrl: fake.baseUrl,
    kind: "remote",
  });
  await post("/sites/" + site.id + "/login", { token: fake.token });
}
const vite = await createServer({
  server: { host: "127.0.0.1", port: 1430, strictPort: true, cors: false },
  plugins: [
    {
      name: "fixture",
      configureServer(v) {
        v.middlewares.use(async (req, res, next) => {
          if (!req.url.startsWith("/__drive/")) return next();
          if (
            req.headers.host !== "127.0.0.1:1430" ||
            req.headers["sec-fetch-site"] !== "same-origin"
          )
            return res.writeHead(403).end();
          res.setHeader("Cache-Control", "no-store");
          if (
            req.url === "/__drive/bootstrap" &&
            req.method === "POST" &&
            req.headers.origin === origin &&
            req.headers["x-drive-demo"] === "1"
          )
            return res.end(JSON.stringify(boot));
          const match = /^\/__drive\/media\/(compat-)?([a-f0-9]{64})$/.exec(
            req.url,
          );
          if (!match || req.method !== "GET") return res.writeHead(404).end();
          try {
            const headers = { authorization };
            if (req.headers.range) headers.range = req.headers.range;
            const r = await fetch(
              boot.baseUrl +
                (match[1]
                  ? "/artifacts/" + match[2]
                  : "/files/" + match[2] + "/content"),
              { headers },
            );
            for (const k of [
              "Content-Type",
              "Content-Range",
              "Content-Length",
              "Accept-Ranges",
            ])
              if (r.headers.has(k)) res.setHeader(k, r.headers.get(k));
            res.writeHead(r.status);
            if (!r.body) return res.end();
            const stream = Readable.fromWeb(r.body);
            res.on("close", () => stream.destroy());
            stream.on("error", () => res.destroy()).pipe(res);
          } catch {
            res.writeHead(502).end();
          }
        });
      },
    },
  ],
});
await vite.listen();
console.log("示例空间", origin);
async function close() {
  fake?.server.close();
  const done =
    child.exitCode === null ? once(child, "exit") : Promise.resolve();
  child.stdin.end();
  await Promise.all([vite.close(), done]);
  await rm(profile, { recursive: true, force: true });
}
process.once("SIGINT", close);
process.once("SIGTERM", close);

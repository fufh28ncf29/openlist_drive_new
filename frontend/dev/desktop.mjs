import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { resolve } from "node:path";

// Prepare a host-native debug sidecar. Never replace a real linked core with
// a stub when the caller has specified a linked source tree.
const host = execFileSync("rustc", ["-vV"], { encoding: "utf8" }).match(
  /^host: ([\w-]+)/m,
)?.[1];
if (!host || !/(windows|apple-darwin)/.test(host))
  throw Error("需要 Windows 或 macOS 的 Rust 主机工具链");
const dir = resolve("src-tauri/binaries");
mkdirSync(dir, { recursive: true });
const dest = resolve(
  dir,
  "drive-sidecar-" + host + (host.includes("windows") ? ".exe" : ""),
);
const linked = process.env.DRIVE_LINKED_BACKEND;
const flags = linked
  ? ["-mod=mod", "-tags", "openlist_real,openlist_embedded"]
  : [];
execFileSync("go", ["build", ...flags, "-o", dest, "./cmd/drive-sidecar"], {
  cwd: linked || "../backend",
  stdio: "inherit",
});

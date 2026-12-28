import { execFileSync } from "node:child_process";

execFileSync(
  process.platform === "win32" ? "python" : "python3",
  ["../native/prepare.py", "desktop", ...(process.env.DRIVE_STUB === "1" ? ["--stub"] : [])],
  { stdio: "inherit" },
);

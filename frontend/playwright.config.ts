import { defineConfig } from "@playwright/test";
const baseURL = "http://127.0.0.1:1430";
export default defineConfig({
  testDir: "tests",
  testMatch:
    process.env.DRIVE_REAL_HOST === "1"
      ? "**/linked.spec.ts"
      : "**/drive.spec.ts",
  workers: 1,
  timeout: 35000,
  expect: { timeout: 7000 },
  use: {
    baseURL,
    viewport: { width: 1280, height: 820 },
    actionTimeout: 8000,
    launchOptions: {
      executablePath: process.env.CHROMIUM_PATH,
      args: ["--disable-dev-shm-usage", "--disable-gpu"],
    },
  },
  webServer: {
    command: "node dev/demo.mjs",
    url: baseURL,
    timeout: 180000,
    gracefulShutdown: { signal: "SIGTERM", timeout: 5000 },
  },
});

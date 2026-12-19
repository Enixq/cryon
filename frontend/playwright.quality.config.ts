import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./e2e",
  testMatch: /quality-(soak|latency)\.spec\.ts/,
  workers: 1,
  reporter: "list",
  outputDir: `output/playwright/quality-phase2-results-${process.env.CRYON_UI_SOAK_SECONDS || "disabled"}${process.env.CRYON_UI_RUN_NAME ? `-${process.env.CRYON_UI_RUN_NAME}` : ""}`,
  use: {
    ...devices["Desktop Chrome"],
    baseURL: "http://127.0.0.1:4174",
    headless: true,
    launchOptions: { executablePath: process.env.CRYON_CHROMIUM_PATH },
    screenshot: "only-on-failure",
  },
  webServer: {
    command: "npm run preview -- --host 127.0.0.1 --port 4174",
    url: "http://127.0.0.1:4174",
    reuseExistingServer: true,
  },
});

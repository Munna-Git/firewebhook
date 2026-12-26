import { defineConfig, devices } from "@playwright/test";

// End-to-end tests drive the real dashboard against a real API, worker and test
// receiver. Run them with `make e2e`, which starts everything (scripts/e2e.sh).
const WEB_PORT = Number(process.env.E2E_WEB_PORT ?? 13001);

export default defineConfig({
  testDir: "./e2e",
  timeout: 90_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1, // one shared database and rate limiter: keep it simple and deterministic
  retries: 0,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  use: {
    baseURL: `http://localhost:${WEB_PORT}`,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    // Lets a pre-installed Chromium be used where downloading one is not possible.
    launchOptions: process.env.PLAYWRIGHT_CHROMIUM_PATH ? { executablePath: process.env.PLAYWRIGHT_CHROMIUM_PATH } : {},
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: `npx next start --port ${WEB_PORT}`,
    url: `http://localhost:${WEB_PORT}/login`,
    reuseExistingServer: false,
    timeout: 60_000,
    env: { API_URL: process.env.E2E_API_URL ?? "http://localhost:18080" },
  },
});

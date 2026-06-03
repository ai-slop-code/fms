import { defineConfig, devices } from '@playwright/test'

/**
 * Offline-first e2e scaffold (spec §9). Runs against a real backend started by
 * e2e/scripts/start-backend.sh (house rule §3.6). Domain convergence scenarios
 * are added by feature specs.
 */
export default defineConfig({
  testDir: './tests',
  // These specs toggle the browser's network state against one shared backend,
  // so they must run serially to stay deterministic.
  fullyParallel: false,
  workers: 1,
  reporter: 'list',
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'http://localhost:8080',
    trace: 'on-first-retry',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  // Start the embedded backend automatically (skip with E2E_NO_SERVER=1 to run
  // against an already-running server, e.g. one started by `make dev`).
  webServer: process.env.E2E_NO_SERVER
    ? undefined
    : {
        command: './scripts/start-backend.sh',
        url: 'http://localhost:8080/healthz',
        reuseExistingServer: !process.env.CI,
        timeout: 120_000,
      },
})

import { defineConfig } from '@playwright/test';

// Run through scripts/e2e.sh, which starts the real stack and sets E2E_*.
export default defineConfig({
  testDir: './e2e',
  timeout: 120_000,
  expect: { timeout: 15_000 },
  workers: 1,
  retries: 0,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never', outputFolder: 'playwright-report' }]] : 'list',
  outputDir: 'test-results',
  use: {
    baseURL: process.env.E2E_BASE_URL,
    // Installed Google Chrome (present on GitHub runners), so no browser download.
    channel: 'chrome',
    // The suite's TLS front uses a CA generated for the run. Only this test
    // browser skips verification; the agent and curl verify the real chain.
    ignoreHTTPSErrors: true,
    locale: 'en-US',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
});

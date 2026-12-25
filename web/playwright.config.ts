import { defineConfig, devices } from '@playwright/test';

// The browser test (spec 0006 item 31): Chromium only, against the real server binary with
// the built frontend and the sample levels. A port of its own, so a dev server can keep 8080.
const port = 8099;

export default defineConfig({
  testDir: './e2e',
  forbidOnly: !!process.env.CI,
  retries: 0,
  reporter: 'list',
  use: { baseURL: `http://localhost:${port}`, trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: './e2e/serve.sh',
    env: { PORT: String(port), LEVELS_DIR: '../levels/samples' },
    url: `http://localhost:${port}/up`,
    reuseExistingServer: false,
    timeout: 120_000,
  },
});

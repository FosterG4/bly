import { defineConfig, devices } from '@playwright/test';

// E2E against a running hub + dashboard. Start them first:
//   hub:  DATABASE_URL=... GBACKUP_ADMIN_PASSWORD=... GBACKUP_KEK=... \
//         GBACKUP_DASHBOARD_ORIGIN=http://127.0.0.1:3000 bin/gbackup-hub
//   next: GBACKUP_HUB_URL=https://127.0.0.1:8443 NODE_EXTRA_CA_CERTS=ca.crt pnpm start
const baseURL = process.env.GBACKUP_WEB_URL ?? 'http://127.0.0.1:3000';

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  expect: { timeout: 10_000 },
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: [['list']],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'chromium', use: { ...devices['Desktop Chrome'] } },
    { name: 'mobile', use: { ...devices['Pixel 7'] } },
  ],
});

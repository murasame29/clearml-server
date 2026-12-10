import { defineConfig, devices } from '@playwright/test';

const useDevServer = !process.env.E2E_BASE_URL;
const baseURL = process.env.E2E_BASE_URL ?? 'http://127.0.0.1:5173';
const insecureOrigin = baseURL.startsWith('http://') ? new URL(baseURL).origin : '';

export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  workers: 1,
  retries: process.env.CI ? 1 : 0,
  timeout: 90_000,
  expect: { timeout: 15_000 },
  globalSetup: './e2e/global-setup.ts',
  globalTeardown: './e2e/global-teardown.ts',
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : [['list']],
  use: {
    baseURL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
    launchOptions: insecureOrigin ? { args: [`--unsafely-treat-insecure-origin-as-secure=${insecureOrigin}`] } : undefined,
  },
  webServer: useDevServer
    ? {
        command: 'npm run dev -- --host 127.0.0.1 --port 5173',
        url: 'http://127.0.0.1:5173',
        reuseExistingServer: true,
        timeout: 120_000,
      }
    : undefined,
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 1000 } },
    },
  ],
});

import { defineConfig, devices } from '@playwright/test'

// Runs against the running stack (`make up`). BASE_URL overrides the web address.
export default defineConfig({
  testDir: './e2e',
  timeout: 120_000,
  retries: 0,
  reporter: [['list']],
  use: { baseURL: process.env.BASE_URL ?? 'http://localhost:8080', locale: 'en-GB', trace: 'retain-on-failure' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})

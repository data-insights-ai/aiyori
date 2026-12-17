// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { defineConfig, devices } from '@playwright/test';

// The screenshot sweep (e2e/sweep, `pnpm sweep`): every screen in light and
// dark mode, in German, on the mocks seeded large. Not part of the e2e run.
export default defineConfig({
  testDir: 'e2e/sweep',
  testMatch: '*.screens.ts',
  fullyParallel: true,
  workers: 2,
  reporter: 'list',
  // Deadlines that only catch a hang (AGENTS.md, Tests): Vite compiles a
  // screen's modules on its first request, which on a busy machine takes
  // longer than Playwright's 5 s for a wait.
  timeout: 300_000,
  expect: { timeout: 120_000 },
  use: { baseURL: 'http://localhost:5175', locale: 'de-DE' },
  projects: [
    { name: 'light', use: { ...devices['Desktop Chrome'], colorScheme: 'light' } },
    { name: 'dark', use: { ...devices['Desktop Chrome'], colorScheme: 'dark' } },
  ],
  webServer: {
    command: './node_modules/.bin/vite --mode mock --port 5175 --strictPort',
    env: { VITE_MOCK_SCALE: 'large' },
    url: 'http://localhost:5175',
    reuseExistingServer: false,
  },
});

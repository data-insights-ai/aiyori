// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { defineConfig, devices } from '@playwright/test';

// axe over every page of the built site (make docs), served at /docs/ as
// the web image serves it.
export default defineConfig({
  testDir: '.',
  testMatch: 'a11y.spec.ts',
  outputDir: 'test-results',
  fullyParallel: true,
  // As in web/playwright.config.ts: several worktrees share one machine.
  workers: process.env.CI ? '50%' : 2,
  forbidOnly: !!process.env.CI,
  reporter: 'dot',
  // A deadline that only catches a hang (AGENTS.md, Tests): axe over a
  // large page, such as the schemas', takes minutes on a busy machine.
  timeout: 600_000,
  use: { baseURL: 'http://localhost:4175' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: './node_modules/.bin/vitepress preview --port 4175',
    cwd: '..',
    url: 'http://localhost:4175/docs/',
    // Never reuse a server: one on this port may serve another worktree.
    reuseExistingServer: false,
  },
});

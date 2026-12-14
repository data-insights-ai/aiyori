// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { defineConfig, devices } from '@playwright/test';

// End-to-end tests run against the app on its mocks, so they need no
// backend; the installable app (e2e/pwa.spec.ts) against a build, whose
// worker the mock worker would displace; the app under the policy it is
// served with (e2e/policy.spec.ts) against a build on its mocks, which
// `vite preview` serves under that policy (vite/servedPolicy.ts).
// The ports, 5174, 5176 and 5177 unless E2E_PORT, E2E_PWA_PORT and
// E2E_POLICY_PORT say otherwise: a single spec runs beside another
// worktree's suite.
const port = process.env.E2E_PORT ?? '5174';
const pwaPort = process.env.E2E_PWA_PORT ?? '5176';
const policyPort = process.env.E2E_POLICY_PORT ?? '5177';
// E2E_PWA=0 and E2E_POLICY=0 (make e2e with another spec) skip the build
// that only that spec needs.
const pwa = process.env.E2E_PWA !== '0';
const policy = process.env.E2E_POLICY !== '0';

/** Builds the app in mode (mock: on its mocks) into dist-e2e/<name> and
 * serves it on port at; each build empties only its own folder. The pwa
 * and policy previews run side by side on purpose, each on its own folder
 * and port, so they pass --bypass-lock: Vite refuses a second preview of a
 * project otherwise. */
const built = (name: string, mode: string, at: string) => ({
  command: `./node_modules/.bin/vite build --mode ${mode} --outDir dist-e2e/${name} --emptyOutDir --logLevel warn && ./node_modules/.bin/vite preview --outDir dist-e2e/${name} --port ${at} --strictPort --bypass-lock`,
  url: `http://localhost:${at}`,
  reuseExistingServer: false,
  timeout: 180_000,
});

export default defineConfig({
  testDir: 'e2e',
  fullyParallel: true,
  // Two browsers locally: several worktrees share one machine, and each
  // Chromium worker holds GiBs. CI keeps its default of half the cores.
  workers: process.env.CI ? '50%' : 2,
  forbidOnly: !!process.env.CI,
  // JUnit for the release gate and CI, beside the other reports in build/.
  reporter: [['list'], ['junit', { outputFile: '../build/e2e/junit.xml' }]],
  use: { baseURL: `http://localhost:${port}` },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
      testIgnore: [
        'pwa.spec.ts',
        'policy.spec.ts',
        'phone.spec.ts',
        'keyboard.spec.ts',
        'touch.spec.ts',
      ],
    },
    // Every spec on a phone's viewport and touch screen too, in
    // Chromium, which the machines have; phone.spec.ts only here.
    {
      name: 'phone',
      use: { ...devices['iPhone 13'], defaultBrowserType: 'chromium' },
      testIgnore: ['pwa.spec.ts', 'policy.spec.ts', 'keyboard.spec.ts'],
    },
    // Safari's engine on an iPhone, for what WebKit does its own way: the
    // keyboard over the page (keyboard.spec.ts).
    {
      name: 'iphone',
      use: { ...devices['iPhone 13'] },
      testMatch: ['keyboard.spec.ts', 'forward.spec.ts', 'touch.spec.ts'],
    },
    {
      name: 'pwa',
      use: { ...devices['Desktop Chrome'], baseURL: `http://localhost:${pwaPort}` },
      testMatch: 'pwa.spec.ts',
    },
    {
      name: 'policy',
      use: { ...devices['Desktop Chrome'], baseURL: `http://localhost:${policyPort}` },
      testMatch: 'policy.spec.ts',
    },
  ],
  // Never reuse a server: one on these ports may serve another worktree.
  webServer: [
    {
      command: `AIYORI_E2E=1 ./node_modules/.bin/vite --mode mock --port ${port} --strictPort`,
      url: `http://localhost:${port}`,
      reuseExistingServer: false,
    },
    ...(pwa ? [built('pwa', 'production', pwaPort)] : []),
    ...(policy ? [built('policy', 'mock', policyPort)] : []),
  ],
});

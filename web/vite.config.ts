// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

import { appShell } from './vite/appShell.ts';
import { pdfAssets } from './vite/pdfAssets.ts';
import { servedPolicy } from './vite/servedPolicy.ts';
import { textParts } from './vite/textParts.ts';

// `pnpm dev:mock` runs the app on the MSW mocks (src/mocks), without a
// backend, and the documentation's dev server beside it at /docs/.
// `pnpm dev` proxies /api and /docs to the local stack's Caddy, which
// serves both in the web image as well.
export default defineConfig(({ mode, isPreview }) => ({
  plugins: [react(), appShell(), pdfAssets(), textParts()],
  // The mock worker (`msw init mock-public`) is served only in mock mode,
  // so it never reaches a production build.
  publicDir: mode === 'mock' ? 'mock-public' : 'public',
  // The dependency scan reads the app's own page only. By default it reads
  // every HTML file under web/, the end-to-end builds' dist-e2e/*/index.html
  // too, which that build (playwright.config.ts) deletes and writes again
  // while the scan runs. A scan that fails skips pre-bundling: the first
  // pages find their dependencies one by one, each find bundles them
  // again, and a page the server cannot reload (the suite's, without HMR)
  // ends up with two copies of React ("Invalid hook call").
  optimizeDeps: { entries: ['index.html'] },
  server: {
    port: 5173,
    // The end-to-end suite's server (playwright.config.ts) neither watches
    // nor reloads: a file written meanwhile, by a generator or a checkout
    // beside the run, would reload every page under test, and the mocks,
    // which live in the page, would start over signed out.
    ...(process.env.AIYORI_E2E ? { watch: null, hmr: false } : {}),
    // The app reads the emoji short codes the server reads too
    // (chat/emojipicker/shortcodes.ts); tests also the mention cases the Go
    // tests read, the server's module list (src/app/features.test.ts) and
    // the API contract (src/mocks/paging.test.ts); nothing else of the
    // repository outside web/ is served.
    fs: {
      allow: [
        '.',
        '../internal/chat/reactions/emojidata/shortcodes.json',
        ...(mode === 'test'
          ? [
              '../internal/chat/mentions/testdata',
              '../internal/app/features',
              // The folder: the file alone is refused as openapi.yaml?raw
              // once the test cache holds the test that imports it.
              '../api',
            ]
          : []),
      ],
    },
    proxy: {
      // ws: the realtime connection (/api/v1/realtime/connection) is a
      // WebSocket; without it a page on the local stack has no live events.
      '/api': { target: 'https://localhost:8443', changeOrigin: true, secure: false, ws: true },
      '/docs':
        mode === 'mock'
          ? { target: 'http://localhost:5179' }
          : { target: 'https://localhost:8443', changeOrigin: true, secure: false },
    },
  },
  // `vite preview` serves the builds for e2e/pwa.spec.ts and
  // e2e/policy.spec.ts, which need no backend. It would inherit the proxy
  // above, and a local stack's 401 on /api/v1/me reads as signed out,
  // which clears the shell's caches. It serves the builds under the app's
  // served policy (vite/servedPolicy.ts).
  preview: {
    proxy: {},
    ...(isPreview ? { headers: { 'Content-Security-Policy': servedPolicy() } } : {}),
  },
  test: {
    environment: 'jsdom',
    globals: true,
    setupFiles: ['src/test/setup.ts'],
    include: ['src/**/*.test.{ts,tsx}', 'vite/**/*.test.ts'],
    // A worker runs file after file on the modules it has loaded and warmed
    // up, instead of loading the app again for each: the suite takes a
    // fifth of the time on two cores, and a file's first test no longer
    // pays the start-up within its time limit. Each test still starts on
    // fresh mocks, query clients and DOM, and src/test/setup.ts resets what
    // a module keeps beyond them (a new store of that kind belongs there).
    isolate: false,
    // Only catch a hang: a test waits for events, never for a time, so
    // how busy the machine is decides how long it takes, never whether
    // it passes (AGENTS.md, tests). The same for the hooks, whose
    // afterEach waits for the test's requests (src/test/setup.ts).
    testTimeout: 120_000,
    hookTimeout: 120_000,
    // The design system imports its own stylesheets; Vite handles them.
    server: { deps: { inline: ['@data-insights-ai/ui'] } },
  },
}));

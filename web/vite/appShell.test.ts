// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { appShell, dynamicFiles, shellFiles, themeColours } from './appShell';

// The api draws the installed app's icons on the page's ground and names
// it in its manifest; it has no design system to read, so it keeps the
// colour as a constant that must follow the design system.
test("the api names the design system's ground", () => {
  const go = readFileSync(
    resolve(import.meta.dirname, '../../internal/identity/pictures/logosquare.go'),
    'utf8',
  );
  const constant = /const AppGround = "(#[0-9a-f]{6})"/.exec(go)?.[1];
  expect(constant, 'update AppGround in internal/identity/pictures/logosquare.go').toBe(
    themeColours().light.toLowerCase(),
  );
});

// The mock mode serves mock-public/, so the app's own icons, which the
// banner for the Home Screen shows, come from the plugin.
test('the dev server serves the app icons in every mode', () => {
  const served = new Map<string, (...args: unknown[]) => void>();
  const { configureServer } = appShell();
  if (typeof configureServer !== 'function') throw new Error('no configureServer');
  void configureServer.call(
    {} as never,
    {
      middlewares: {
        use: (path: string, handle: (...args: unknown[]) => void) => served.set(path, handle),
      },
    } as never,
  );
  const res = { setHeader: vi.fn(), end: vi.fn() };
  const next = vi.fn();
  served.get('/icons')?.({ url: '/apple-touch-icon.png' }, res, next);
  expect(res.setHeader).toHaveBeenCalledWith('Content-Type', 'image/png');
  expect(res.end).toHaveBeenCalledOnce();
  served.get('/icons')?.({ url: '/none.png' }, res, next);
  expect(next).toHaveBeenCalledOnce();
});

// The manifest and iOS's icon carry the workspace's name and logo from the
// api: a precached copy would keep Aiyori's.
test('the worker precaches no file the api answers', () => {
  const files = shellFiles(
    ['index.html', 'manifest.webmanifest', 'assets/index-abc.js'],
    resolve(import.meta.dirname, '../public'),
  );
  expect(files).toContain('/index.html');
  expect(files).toContain('/icons/icon-192.png');
  for (const file of dynamicFiles) expect(files).not.toContain(file);
});

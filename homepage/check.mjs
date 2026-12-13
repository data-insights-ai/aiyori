// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The built public website in a browser (make pages-check): the homepage
// meets WCAG 2.2 AA as far as axe can tell, at desk and phone width, light
// and dark, without scrolling sideways; it and the handbook's start page
// load everything from the site itself (no font, CDN or tracker elsewhere)
// and nothing they load fails; the license texts it owes are there.
// Playwright and axe are the documentation site's (docs/package.json), so
// the homepage needs no packages of its own.
//
// Usage: node homepage/check.mjs <out> <base> [<screenshot dir>]
import { readFile, stat } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createRequire } from 'node:module';
import { extname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const repo = fileURLToPath(new URL('..', import.meta.url));
const require = createRequire(join(repo, 'docs/package.json'));
const { chromium } = require('@playwright/test');
const AxeBuilder = require('@axe-core/playwright').default;

const out = resolve(process.argv[2] ?? 'build/pages');
const base = process.argv[3] ?? '/aiyori/';
const shots = process.argv[4];

const types = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css',
  '.js': 'text/javascript',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.woff2': 'font/woff2',
  '.json': 'application/json',
  '.txt': 'text/plain; charset=utf-8',
};

/** Serves the site as GitHub Pages does: under base, a folder by its index.html, a page without .html. */
async function file(path) {
  for (const candidate of [path, `${path}.html`, join(path, 'index.html')]) {
    const info = await stat(candidate).catch(() => null);
    if (info?.isFile()) return candidate;
  }
  return null;
}
const server = createServer(async (req, res) => {
  const path = decodeURIComponent(new URL(req.url ?? '/', 'http://localhost').pathname);
  const found = path.startsWith(base) ? await file(join(out, path.slice(base.length))) : null;
  if (found === null || !found.startsWith(out)) {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, { 'content-type': types[extname(found)] ?? 'application/octet-stream' });
  res.end(await readFile(found));
});
await new Promise((ready) => server.listen(0, '127.0.0.1', () => ready(undefined)));
const address = server.address();
const origin = `http://127.0.0.1:${typeof address === 'object' && address ? address.port : 0}`;

const problems = [];

// The license texts the site owes those who receive what it ships.
for (const path of ['ui/LICENSE.txt', 'ui/fonts/OFL-IBM-Plex.txt', 'ui/fonts/OFL-Space-Grotesk.txt', 'docs/THIRD_PARTY_LICENSES.txt']) {
  const response = await fetch(`${origin}${base}${path}`);
  const text = response.ok ? await response.text() : '';
  if (text.trim() === '') problems.push(`${path}: missing or empty (${response.status})`);
}
const browser = await chromium.launch();
try {
  for (const colorScheme of ['light', 'dark']) {
    for (const [width, height] of [[1440, 900], [390, 844]]) {
      const context = await browser.newContext({ colorScheme, viewport: { width, height }, reducedMotion: 'reduce' });
      const page = await context.newPage();
      const at = `${colorScheme} ${width}px`;
      page.on('request', (r) => {
        if (!r.url().startsWith(origin)) problems.push(`${at}: request outside the site: ${r.url()}`);
      });
      page.on('response', (r) => {
        if (r.status() >= 400) problems.push(`${at}: ${r.status()} for ${r.url()}`);
      });
      page.on('console', (m) => {
        if (m.type() === 'error') problems.push(`${at}: console: ${m.text()}`);
      });
      for (const path of ['', 'docs/']) {
        await page.goto(`${origin}${base}${path}`, { waitUntil: 'networkidle' });
      }
      await page.goto(`${origin}${base}`, { waitUntil: 'networkidle' });
      const theme = await page.evaluate(() => document.documentElement.dataset.theme);
      if (theme !== colorScheme) problems.push(`${at}: data-theme is ${theme}`);
      const sideways = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
      if (sideways) problems.push(`${at}: the page scrolls sideways`);
      const result = await new AxeBuilder({ page })
        .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
        .analyze();
      for (const v of result.violations) {
        problems.push(`${at}: ${v.id}: ${v.help} (${v.nodes.map((n) => n.target.join(' ')).join(', ')})`);
      }
      if (shots) await page.screenshot({ path: join(shots, `homepage-${colorScheme}-${width}.png`), fullPage: true });
      await context.close();
    }
  }
} finally {
  await browser.close();
  server.close();
}

for (const p of problems) console.error(p);
if (problems.length > 0) process.exit(1);

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Fails when the first load of the built app passes its gzip budget: the
// scripts and stylesheets dist/index.html names (the entry and what Vite
// preloads with it) and the largest language's start texts, which the page
// waits for before it shows (src/i18n/i18n.ts, vite/textParts.ts), gzipped
// at the level Caddy serves them (gzip -3, deploy/web/Caddyfile). The
// signed-in texts, the message editor, the Markdown renderer and every
// page load later (docs/explanation/frontend.md,
// Features, First load). Set the budget from the measured size with a small
// margin when a change rightly grows the shell.
import { readdirSync, readFileSync } from 'node:fs';
import { gzipSync } from 'node:zlib';

const budget = 535_000;

const dist = new URL('../dist/', import.meta.url);
const gzipped = (file) => gzipSync(readFileSync(new URL(file, dist)), { level: 3 }).length;
const html = readFileSync(new URL('index.html', dist), 'utf8');
const files = new Set(
  [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g)].map((m) => m[1]),
);
const languages = readdirSync(new URL('../src/i18n/locales/', import.meta.url))
  .filter((name) => name.endsWith('.json'))
  .map((name) => name.slice(0, -'.json'.length));
const texts = readdirSync(new URL('assets/', dist))
  .filter((name) => languages.some((lng) => new RegExp(`^${lng}-start-[\\w-]+\\.js$`).test(name)))
  .map((name) => `assets/${name}`);
if (texts.length !== languages.length) {
  console.error(
    `found ${texts.length} start texts for ${languages.length} languages in dist/assets`,
  );
  process.exit(1);
}
const largestTexts = Math.max(...texts.map(gzipped));
let total = largestTexts;
for (const file of files) total += gzipped(file);
const kB = (bytes) => `${(bytes / 1000).toFixed(1)} kB`;
if (total > budget) {
  console.error(
    `the first load is ${kB(total)} gzipped, over its budget of ${kB(budget)} (web/scripts/first-load-budget.mjs)`,
  );
  process.exit(1);
}
console.log(
  `first load: ${kB(total)} gzipped of ${kB(budget)} (${files.size} files and ${kB(largestTexts)} of texts)`,
);

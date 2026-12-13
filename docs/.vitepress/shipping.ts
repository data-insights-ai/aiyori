// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The packages whose code reaches the site's visitors: VitePress's client
// and default theme with what they bundle (Vue, VueUse, the focus trap,
// the local search and its highlighting, DocSearch's styles). make
// licenses-docs holds them to the licenses a shipped dependency may have.
// Reads `pnpm licenses list --json` and writes the part of it for these
// packages; a package missing from it fails, so the list cannot silently
// match nothing. Shiki only runs at build time, and the theme's icon data
// (@iconify-json/simple-icons, CC0-1.0) ships only for social links, which
// the site does not use.
import { readFileSync } from 'node:fs';

const shipping = new Set([
  'vitepress',
  'vue',
  '@vue/runtime-core',
  '@vue/runtime-dom',
  '@vue/reactivity',
  '@vue/shared',
  '@vue/devtools-api',
  '@vueuse/core',
  '@vueuse/shared',
  '@vueuse/integrations',
  'focus-trap',
  'tabbable',
  'mark.js',
  'minisearch',
  '@docsearch/css',
]);

interface Package {
  name: string;
}

const byLicense = JSON.parse(readFileSync(0, 'utf8')) as Record<string, Package[]>;
const found = new Set<string>();
const out: Record<string, Package[]> = {};
for (const [license, packages] of Object.entries(byLicense)) {
  const shipped = packages.filter((p) => shipping.has(p.name));
  shipped.forEach((p) => found.add(p.name));
  if (shipped.length > 0) out[license] = shipped;
}
const missing = [...shipping].filter((name) => !found.has(name));
if (missing.length > 0) {
  console.error(`shipping.ts: not among the dependencies: ${missing.join(', ')}`);
  process.exit(1);
}
process.stdout.write(JSON.stringify(out));

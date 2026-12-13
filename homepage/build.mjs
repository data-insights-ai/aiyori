// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Assembles the homepage into the public website (make pages), beside the
// handbook that make pages builds into <out>/docs/. The page is static HTML
// with no React: it uses the design system's stylesheet and the stylesheets
// of the components whose markup it writes, taken from the web app's
// installed @data-insights-ai/ui (as web/vite/appShell.ts reads its
// tokens), so the look is the system's and a new version restyles it.
// It fails when the page names a design-system class the stylesheets no
// longer define, or links a file the site does not hold.
//
// Usage: node homepage/build.mjs <out>
import { copyFileSync, cpSync, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const repo = resolve(here, '..');
const out = resolve(process.argv[2] ?? 'build/pages');

// The components whose classes index.html writes.
const components = [
  'actions/Button/Button.css',
  'text/TextLink/TextLink.css',
  'text/Eyebrow/Eyebrow.css',
  'text/blocks/PointList/PointList.css',
  'layout/page/PageHeader/PageHeader.css',
  'shell/SkipLink/SkipLink.css',
];

const ui = dirname(createRequire(join(repo, 'web/package.json')).resolve('@data-insights-ai/ui/styles.css'));
const styles = readFileSync(join(ui, 'styles.css'), 'utf8');
const componentStyles = components.map((c) => readFileSync(join(ui, 'components', c), 'utf8')).join('\n');

/** A colour token of the design system, for the browser's bar (as appShell.ts). */
function token(name) {
  const found = new RegExp(`--di-${name}:\\s*(#[0-9a-fA-F]{6})`).exec(styles)?.[1];
  if (!found) throw new Error(`the design system no longer defines --di-${name}`);
  return found;
}

let html = readFileSync(join(here, 'index.html'), 'utf8');
html = html.replaceAll('{{paper-ground}}', token('paper-ground')).replaceAll('{{night-ground}}', token('night-ground'));

mkdirSync(join(out, 'ui'), { recursive: true });
writeFileSync(join(out, 'index.html'), html);
writeFileSync(join(out, 'ui/styles.css'), styles);
writeFileSync(join(out, 'ui/components.css'), componentStyles);
// The fonts folder holds their SIL Open Font License texts.
cpSync(join(ui, 'fonts'), join(out, 'ui/fonts'), { recursive: true });
// The design system's license asks for a copy to everyone who receives it; .txt, so Pages
// serves it as text instead of a download.
copyFileSync(join(ui, '..', '..', 'LICENSE'), join(out, 'ui/LICENSE.txt'));
for (const file of ['homepage.css', 'theme.js']) copyFileSync(join(here, file), join(out, file));
cpSync(join(repo, '.github/screenshots'), join(out, 'screenshots'), { recursive: true });
mkdirSync(join(out, 'icons'), { recursive: true });
for (const icon of ['favicon.svg', 'logo.svg', 'apple-touch-icon.png']) {
  copyFileSync(join(repo, 'web/public/icons', icon), join(out, 'icons', icon));
}

const problems = [];

const defined = styles + componentStyles;
for (const [, classes = ''] of html.matchAll(/class="([^"]*)"/g)) {
  for (const name of classes.split(/\s+/)) {
    if (name.startsWith('di-') && !new RegExp(`\\.${name}(?![\\w-])`).test(defined)) {
      problems.push(`index.html: the design system no longer defines .${name}`);
    }
  }
}

// A link without an extension is a handbook page (cleanUrls); a folder
// is its index.html.
function exists(path) {
  const target = join(out, decodeURIComponent(path));
  if (existsSync(target)) return statSync(target).isFile() || existsSync(join(target, 'index.html'));
  return existsSync(`${target}.html`);
}
for (const [, link = ''] of html.matchAll(/(?:href|src)="([^"]*)"/g)) {
  if (/^[a-z]+:/i.test(link) || link.startsWith('#')) continue;
  const path = link.split('#')[0] ?? '';
  if (!exists(path === './' ? 'index.html' : path)) problems.push(`index.html: broken link ${link}`);
}

for (const p of problems) console.error(p);
if (problems.length > 0) process.exit(1);

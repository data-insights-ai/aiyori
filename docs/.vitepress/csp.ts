// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The built site works under the Content-Security-Policy that the web image
// sends with it (deploy/web/Caddyfile, docs_policy): every inline
// script of every page is allowed there by its hash, and no hash is allowed
// that no page needs. Run after the build (make docs-build), so a VitePress
// update that changes its inline scripts fails here, not in a browser.
import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

const dist = fileURLToPath(new URL('dist', import.meta.url));
const caddyfile = fileURLToPath(new URL('../../deploy/web/Caddyfile', import.meta.url));

const needed = new Set<string>();
for (const file of readdirSync(dist, { recursive: true, encoding: 'utf8' })) {
  if (!file.endsWith('.html')) continue;
  const html = readFileSync(join(dist, file), 'utf8');
  for (const [, attributes = '', body = ''] of html.matchAll(/<script([^>]*)>([\s\S]*?)<\/script>/g)) {
    if (/\bsrc=/.test(attributes)) continue;
    needed.add(`'sha256-${createHash('sha256').update(body).digest('base64')}'`);
  }
}

const policy = /\(docs_policy\) \{\n\theader Content-Security-Policy "([^"]*)"/.exec(readFileSync(caddyfile, 'utf8'))?.[1];
if (policy === undefined) {
  console.error('deploy/web/Caddyfile: no Content-Security-Policy in the docs_policy snippet');
  process.exit(1);
}
const allowed = new Set(policy.match(/'sha256-[^']+'/g) ?? []);
const missing = [...needed].filter((h) => !allowed.has(h));
const unused = [...allowed].filter((h) => !needed.has(h));
for (const h of missing) console.error(`deploy/web/Caddyfile: the docs' script-src lacks ${h}, which an inline script of the site needs`);
for (const h of unused) console.error(`deploy/web/Caddyfile: the docs' script-src allows ${h}, which no page needs`);
if (missing.length + unused.length > 0) process.exit(1);

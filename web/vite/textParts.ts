// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The texts of a language in two parts, each a chunk of its own: `start`,
// what the page shows before anyone is signed in (sign-in, joining, the
// failures and update dialogs), loaded before the first render; and
// `signedIn`, the rest, which the signed-in frame loads before it shows
// (src/i18n/i18n.ts, src/app/baseRoutes.tsx). A locale file stays one
// file; `./locales/en.json?part=start` is the part's subset of it.
import { readFileSync } from 'node:fs';

import type { Plugin } from 'vite';

/** The text keys (and everything under them) of the start part. */
const startKeys = [
  'app',
  'ui',
  'lists',
  // The offline page (OfflineShell) may show before the rest loads.
  'navigation',
  'identity.signIn',
  'identity.join',
  'identity.signOn',
  'identity.demo',
  'identity.error',
  'identity.role',
  'identity.copy',
  'identity.copied',
];

type TextPart = 'start' | 'signedIn';

type Texts = { [key: string]: string | Texts };

/** The part of texts that belongs to part, by startKeys. */
function textPart(texts: Texts, part: TextPart, at = ''): Texts {
  const out: Texts = {};
  for (const [key, value] of Object.entries(texts)) {
    const path = at === '' ? key : `${at}.${key}`;
    if (startKeys.includes(path)) {
      if (part === 'start') out[key] = value;
    } else if (typeof value === 'object' && startKeys.some((k) => k.startsWith(`${path}.`))) {
      const inner = textPart(value, part, path);
      if (Object.keys(inner).length > 0) out[key] = inner;
    } else if (part === 'signedIn') out[key] = value;
  }
  return out;
}

const partQuery = /^(.+\/locales\/[a-z]+\.json)\?part=(start|signedIn)$/;

/** Serves `locales/<lng>.json?part=<part>` as a module of that part's
 * texts. */
export function textParts(): Plugin {
  return {
    name: 'aiyori-text-parts',
    enforce: 'pre',
    // A part's chunk is named after its language and part (en-start-…),
    // which scripts/first-load-budget.mjs reads.
    config: () => ({
      build: {
        rolldownOptions: {
          output: {
            chunkFileNames: (chunk) => {
              const part = /\?part=(\w+)$/.exec(chunk.facadeModuleId ?? '')?.[1];
              return part ? `assets/[name]-${part}-[hash].js` : 'assets/[name]-[hash].js';
            },
          },
        },
      },
    }),
    load(id) {
      const match = partQuery.exec(id);
      if (!match?.[1] || !match[2]) return null;
      this.addWatchFile(match[1]);
      const texts = JSON.parse(readFileSync(match[1], 'utf8')) as Texts;
      // JSON.parse of a string literal is the fastest way to load a large
      // object, and keeps the module out of Vite's JSON plugin.
      const json = JSON.stringify(textPart(texts, match[2] as TextPart));
      return { code: `export default JSON.parse(${JSON.stringify(json)});`, moduleType: 'js' };
    },
  };
}

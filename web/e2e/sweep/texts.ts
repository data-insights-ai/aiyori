// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { readFileSync } from 'node:fs';

type Tree = { [key: string]: string | Tree };

const read = (lang: string) =>
  JSON.parse(
    readFileSync(new URL(`../../src/i18n/locales/${lang}.json`, import.meta.url), 'utf8'),
  ) as Tree;

function flatten(tree: Tree, prefix = '', out = new Map<string, string>()) {
  for (const [k, v] of Object.entries(tree)) {
    if (typeof v === 'string') out.set(prefix + k, v);
    else flatten(v, `${prefix}${k}.`, out);
  }
  return out;
}

const en = flatten(read('en'));
const de = flatten(read('de'));

/** The German text of an English one, so the sweep reads in English but
 * finds the German page: the key of the first English match, in German,
 * with its {{placeholders}} filled. */
export function german(english: string, vars: Record<string, string | number> = {}): string {
  const key = [...en].find(([, v]) => v === english)?.[0];
  const text = key === undefined ? undefined : de.get(key);
  if (text === undefined) throw new Error(`no German text for "${english}"`);
  return text.replace(/\{\{(\w+)\}\}/g, (_, name: string) => String(vars[name] ?? ''));
}

/** The German text as a pattern, its placeholders matching anything. */
export function germanPattern(english: string): RegExp {
  const marker = '\u0000';
  const text = german(english, { count: marker, name: marker });
  const escaped = text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return new RegExp(`^${escaped.replaceAll(marker, '.+')}`);
}

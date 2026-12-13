// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import i18next from 'i18next';

import de from './locales/de.json';
import en from './locales/en.json';
import es from './locales/es.json';
import { entryOf, pickLanguage, unknownValue } from './i18n';

test('picks the first supported browser language', () => {
  expect(pickLanguage(['fr-FR', 'de-AT', 'en'])).toBe('de');
  expect(pickLanguage(['es-419'])).toBe('es');
  expect(pickLanguage(['fr', 'it'])).toBe('en');
});

function keys(value: object, prefix = ''): string[] {
  return Object.entries(value).flatMap(([key, child]) =>
    typeof child === 'object' && child !== null
      ? keys(child as object, `${prefix}${key}.`)
      : [`${prefix}${key}`],
  );
}

test('every language has every text', () => {
  const english = keys(en).sort();
  expect(keys(de).sort()).toEqual(english);
  expect(keys(es).sort()).toEqual(english);
});

// The code's own keys: a text the code asks for that no language has shows
// as its key on the page, which the test above does not see.
const sources = import.meta.glob<string>(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}'], {
  query: '?raw',
  import: 'default',
  eager: true,
});

test('every text the code asks for exists', () => {
  const known = new Set(keys(en).map((key) => key.replace(/_(zero|one|two|few|many|other)$/, '')));
  const missing = Object.entries(sources).flatMap(([file, source]) =>
    [...source.matchAll(/\bt\(\s*'([a-zA-Z][\w.-]*)'/g)]
      .map((match) => match[1] ?? '')
      .filter((key) => key.includes('.') && !known.has(key))
      .map((key) => `${file}: ${key}`),
  );
  expect(missing).toEqual([]);
});

/** The texts under a key of English, or undefined where it is none. */
function textsAt(path: string): unknown {
  return path
    .split('.')
    .reduce<unknown>(
      (o, k) => (typeof o === 'object' && o !== null ? (o as never)[k] : undefined),
      en,
    );
}

// A text named after a value (`chat.kind.${kind}`): the code names the
// group, the value picks the text. Each group must be there, and a value
// written as a fallback (`${problem ?? 'failed'}`) must have its text.
test('every group of texts the code picks from by a value exists, with its fallback', () => {
  const missing = Object.entries(sources).flatMap(([file, source]) =>
    [...source.matchAll(/\bt\(\s*`([a-zA-Z][\w.]*)\.\$\{[^}]*?(?:\?\?\s*'(\w+)')?\s*\}`/g)].flatMap(
      ([, group = '', fallback]) => {
        const texts = textsAt(group);
        if (typeof texts !== 'object' || texts === null) return [`${file}: ${group}`];
        return fallback === undefined || fallback in texts ? [] : [`${file}: ${group}.${fallback}`];
      },
    ),
  );
  expect(missing).toEqual([]);
});

/** A text's placeholders ({{name}}), sorted. */
const placeholders = (text: string) => [...text.matchAll(/\{\{\s*(\w+)/g)].map((m) => m[1]).sort();

test('every language fills the same placeholders as English', () => {
  const english = new Map(keys(en).map((key) => [key, String(textsAt(key))]));
  const differ = [de, es].flatMap((texts) =>
    keys(texts).flatMap((key) => {
      const text = key
        .split('.')
        .reduce<unknown>((o, k) => (o as Record<string, unknown>)[k], texts);
      return JSON.stringify(placeholders(String(text))) ===
        JSON.stringify(placeholders(english.get(key) ?? ''))
        ? []
        : [key];
    }),
  );
  expect(differ).toEqual([]);
});

// A newer server may send a value this release has no text for: it shows
// as the value, and a map of known values says it has no entry.
test('a value the release does not know shows as itself', () => {
  expect(unknownValue('holds.exportState.archived')).toBe('archived');
  expect(entryOf({ mcp: 'connectors.protocolMcp' }, 'grpc')).toBeUndefined();
  expect(entryOf({ mcp: 'connectors.protocolMcp' }, 'toString')).toBeUndefined();
  expect(entryOf({ mcp: 'connectors.protocolMcp' }, 'mcp')).toBe('connectors.protocolMcp');
});

// A text the code names after data (a standard emoji's short code, a
// slash command's description) gives its own default, which shows as it is.
test('a text no language has shows its default when it gives one', () => {
  expect(i18next.t('emoji.joy_cat', { defaultValue: ':joy_cat:' })).toBe(':joy_cat:');
  expect(i18next.t('holds.exportState.archived')).toBe('archived');
});

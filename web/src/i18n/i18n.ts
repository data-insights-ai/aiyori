// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';

export const languages = ['en', 'de', 'es'] as const;
export type Language = (typeof languages)[number];

/** A part of a language's texts (vite/textParts.ts): what the page shows
 * before sign-in, or the rest, which the signed-in frame loads. */
export type TextPart = 'start' | 'signedIn';

// Each part of each language is a chunk of its own, loaded when the page
// shows it: the first load carries what one language says before sign-in.
type Load = () => Promise<{ default: object }>;
const texts: Record<Language, Record<TextPart, Load>> = {
  en: {
    start: () => import('./locales/en.json?part=start'),
    signedIn: () => import('./locales/en.json?part=signedIn'),
  },
  de: {
    start: () => import('./locales/de.json?part=start'),
    signedIn: () => import('./locales/de.json?part=signedIn'),
  },
  es: {
    start: () => import('./locales/es.json?part=start'),
    signedIn: () => import('./locales/es.json?part=signedIn'),
  },
};

/** The parts the page has asked for, in each language it switches to. */
const wanted = new Set<TextPart>(['start']);
const loaded = new Set<string>();

async function loadPart(lng: Language, part: TextPart): Promise<void> {
  const name = `${lng}:${part}`;
  if (loaded.has(name)) return;
  const { default: bundle } = await texts[lng][part]();
  i18next.addResourceBundle(lng, 'translation', bundle, true, true);
  loaded.add(name);
}

/** Loads a language's texts into i18next, the parts asked for so far
 * (every part with all), once. */
export async function loadLanguage(lng: Language, all = false): Promise<void> {
  const parts = all ? (Object.keys(texts[lng]) as TextPart[]) : [...wanted];
  await Promise.all(parts.map((part) => loadPart(lng, part)));
}

/** Whether a part of the texts is there in the page's language. */
export function textsLoaded(part: TextPart): boolean {
  return loaded.has(`${i18next.language}:${part}`);
}

/** Loads a part of the texts in the page's language, and in every
 * language it switches to from now on. */
export async function loadTexts(part: TextPart): Promise<void> {
  wanted.add(part);
  await loadPart(i18next.language as Language, part);
}

// The first of the browser's languages that Aiyori speaks, if any.
export function browserLanguage(preferred: readonly string[]): Language | undefined {
  for (const tag of preferred) {
    const base = tag.toLowerCase().split('-')[0];
    const match = languages.find((language) => language === base);
    if (match) return match;
  }
  return undefined;
}

// The browser's language, else English until the workspace's default
// language is known (AppliedPreferences).
export function pickLanguage(preferred: readonly string[]): Language {
  return browserLanguage(preferred) ?? 'en';
}

/** The text of a key no language has: its last part. A text named after a
 * value the server sent (`holds.exportState.${state}`) shows a value this
 * release does not know yet as the value itself, not as the whole key:
 * newer servers add values to their enums (ADR 0033). A text that gives
 * its own default (a standard emoji's `:short_code:`) shows that default:
 * i18next hands every missing text to this handler, defaults included. */
export function unknownValue(key: string, defaultValue?: string): string {
  return defaultValue ?? key.slice(key.lastIndexOf('.') + 1);
}

/** The entry of `map` for a value the server sent, which a newer server
 * may send although this release has no entry for it. */
export function entryOf<V>(map: Readonly<Record<string, V>>, value: string): V | undefined {
  return Object.hasOwn(map, value) ? map[value] : undefined;
}

export async function initI18n(preferred: readonly string[]): Promise<void> {
  const lng = pickLanguage(preferred);
  document.documentElement.lang = lng;
  const { default: bundle } = await texts[lng].start();
  // init replaces every text i18next holds: what was loaded before is gone
  // (unit tests share one module across files and init it in each).
  loaded.clear();
  wanted.clear();
  wanted.add('start');
  loaded.add(`${lng}:start`);
  await i18next.use(initReactI18next).init({
    resources: { [lng]: { translation: bundle } },
    lng,
    // Every language has every text (i18n.test.ts): none falls back.
    fallbackLng: false,
    interpolation: { escapeValue: false },
    parseMissingKeyHandler: unknownValue,
  });
}

/** Switches the app to a language, once its texts are there, and marks
 * the page with it. */
export async function setLanguage(lng: Language): Promise<void> {
  await loadLanguage(lng);
  document.documentElement.lang = lng;
  if (i18next.language !== lng) await i18next.changeLanguage(lng);
}

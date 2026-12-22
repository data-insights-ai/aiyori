// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The locale to format dates, times and numbers in: the app's language
 * as the browser's region writes it ("en-GB": 27 Nov, 17:35), or the
 * language alone when the browser names no region of it. */
export function regional(
  language: string,
  preferred: readonly string[] = navigator.languages,
): string {
  const base = language.toLowerCase();
  return (
    preferred.find((tag) => tag.toLowerCase().startsWith(`${base}-`) && isLocale(tag)) ?? language
  );
}

/** Whether Intl takes the tag: a browser may list one it would throw on. */
function isLocale(tag: string): boolean {
  try {
    return Intl.getCanonicalLocales(tag).length > 0;
  } catch {
    return false;
  }
}

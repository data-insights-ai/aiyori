// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The most characters a home screen shows of a name. */
const shortNameLength = 12;

/** The manifest's short_name as the server makes it (shortName in
 * internal/identity/pictures/appicons.go): the whole name if it fits, else
 * the words from its start that fit, else its first characters with an
 * ellipsis. Characters are code points, as Go's runes. */
export function shortName(name: string): string {
  if (Array.from(name).length <= shortNameLength) return name;
  let short = '';
  for (const word of name.split(/\s+/).filter(Boolean)) {
    const next = short ? `${short} ${word}` : word;
    if (Array.from(next).length > shortNameLength) break;
    short = next;
  }
  short = short.replace(/[\s,;:\-–—&+/|]+$/u, '');
  if (short) return short;
  return (
    Array.from(name)
      .slice(0, shortNameLength - 1)
      .join('')
      .trim() + '…'
  );
}

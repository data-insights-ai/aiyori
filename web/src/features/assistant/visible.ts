// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** Format characters (Unicode Cf: direction overrides and isolates,
 * zero-width spaces and joiners), other default-ignorable ones (fillers,
 * variation selectors) and the blank U+2800 can make a text read
 * otherwise than it is; each shows as its code point instead. The server
 * refuses the same set in addresses and subjects (meetings.Disguised).
 * Whatever a run wrote that a person confirms or accepts shows through
 * it. */
const invisible = /[\p{Cf}\p{Default_Ignorable_Code_Point}⠀]/gu;

export const visible = (s: string): string =>
  s.replace(
    invisible,
    (c) => `⟨U+${(c.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, '0')}⟩`,
  );

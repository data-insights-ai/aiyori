// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
/** An address in a text, written out as it is: escaping it would break
 * the link the message shows. */
const address = /https?:\/\/\S+/g;

/**
 * Escapes what a person wrote as text so that it reads the same once sent,
 * and no more: `*`, `` ` ``, `~` and `\` would format, `_` only at a
 * word's edge (CommonMark never reads one inside a word, so `snake_case`
 * stays as written), `]` only where a link would follow it (`](`, `][`).
 * An address stays as written, and so do
 * `<` and `&`: a message shows no HTML, and a mention's token (`<@id>`)
 * must stay one.
 */
export function escapeText(text: string): string {
  let out = '';
  let from = 0;
  for (const match of text.matchAll(address)) {
    out += escapeWords(text.slice(from, match.index)) + match[0];
    from = match.index + match[0].length;
  }
  return out + escapeWords(text.slice(from));
}

function escapeWords(text: string): string {
  return text.replace(/[\\`*\]~_]/g, (char, at: number) => {
    const next = text[at + 1] ?? '';
    if (char === ']') return next === '(' || next === '[' ? '\\]' : char;
    if (char !== '_') return `\\${char}`;
    const inWord = /[\p{L}\p{N}]/u.test(text[at - 1] ?? '') && /[\p{L}\p{N}]/u.test(next);
    return inWord ? char : '\\_';
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/**
 * Text emoticons and the emoji a message shows for them, as Mattermost
 * renders them: `:)`, `;)`, `:D`, `:P`, `:o`, `<3` and the like. One counts
 * only as a word of its own (after a space or the line's start, before a
 * space, the end or a punctuation mark), so a link's `://` stays text.
 */
const emoticons: readonly [RegExp, string][] = [
  [/:-?\)/, '🙂'],
  [/;-?\)/, '😉'],
  [/:-?D/, '😄'],
  [/:-?[pP]/, '😛'],
  [/[xX]-?D/, '😆'],
  [/:-?o|:-?O/, '😮'],
  [/:-?\(/, '🙁'],
  [/:['’]-?\(/, '😢'],
  [/:-?\//, '😕'],
  [/:-?\|/, '😐'],
  [/:-?\]/, '😏'],
  [/:-?@/, '😡'],
  [/:-?\$/, '😳'],
  [/:-?[sS]/, '😖'],
  [/<\/3/, '💔'],
  [/<3/, '❤️'],
];

/** Every emoticon as one pattern; the group `face` is the emoticon. */
export const emoticonPattern = new RegExp(
  `(?<=^|\\s)(?<face>${emoticons.map(([re]) => re.source).join('|')})(?=$|\\s|[.,!?;:])`,
  'g',
);

/** The emoji for an emoticon `emoticonPattern` found. */
export function emoticonEmoji(face: string): string | undefined {
  return emoticons.find(([re]) => new RegExp(`^(?:${re.source})$`).test(face))?.[1];
}

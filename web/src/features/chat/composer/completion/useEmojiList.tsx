// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { type CompletionList, type ListCaret, useWordCompletion } from './completionList';
import { EmojiEntryGlyph, rememberEmoji, useEmojiEntries } from '../../emojipicker';

/** The `:name` before the caret: a colon at the start or after a space,
 * then at least two letters of a short code. */
export function emojiAt(text: string, caret: number): { start: number; query: string } | undefined {
  const match = /(?:^|\s):([a-z0-9_+-]{2,40})$/i.exec(text.slice(0, caret));
  if (!match?.[1]) return undefined;
  return { start: caret - match[1].length - 1, query: match[1].toLowerCase() };
}

/**
 * Emoji completion, as Mattermost's: `:` and two letters of a short code
 * list the custom and standard emoji whose names hold them; taking one
 * writes the emoji (a custom one as `:name:`) and a space. Escape closes
 * it until the caret leaves the word. A finished `:name:` needs no list:
 * the message shows it as the emoji (emojiMarkdown).
 */
export function useEmojiList({ id, caret }: { id: string; caret: ListCaret }): CompletionList {
  const { t } = useTranslation();
  const word = useWordCompletion(caret, emojiAt);
  const entries = useEmojiEntries(word.query);
  return word.list({
    id: `${id}-emoji`,
    label: t('chat.emojiCompletion.list'),
    count: t('chat.emojiCompletion.count', { count: entries.length }),
    entries,
    option: (e) => ({
      key: e.key,
      label: `:${e.name}:`,
      lead: <EmojiEntryGlyph entry={e} />,
    }),
    content: (e) => `${e.text} `,
    onTaken: (e) => {
      if (!e.custom) rememberEmoji(e.text);
    },
  });
}

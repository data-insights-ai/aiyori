// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { CustomEmoji } from './customEmoji';

/** An emoji the picker offers; `name` is its key under `emoji.` in the
 * locales, which names it for search and for a screen reader. */
export interface Emoji {
  char: string;
  name: string;
  /** Its name where `name` is no key of the locales: a short code's `:joy_cat:`. */
  label?: string;
  /** A custom emoji: `char` and `name` are its `:name:`. */
  custom?: CustomEmoji;
}

/** The picker's groups, each a key under `reactions.group.`. A short,
 * work-chat set; any other emoji still shows when someone reacted with it
 * through the API. */
export const emojiGroups: { group: string; emojis: Emoji[] }[] = [
  {
    group: 'people',
    emojis: [
      { char: '😀', name: 'grinning' },
      { char: '😂', name: 'joy' },
      { char: '😊', name: 'smile' },
      { char: '😉', name: 'wink' },
      { char: '😍', name: 'heartEyes' },
      { char: '🤔', name: 'thinking' },
      { char: '😐', name: 'neutral' },
      { char: '😅', name: 'sweat' },
      { char: '😢', name: 'cry' },
      { char: '😱', name: 'scream' },
      { char: '😠', name: 'angry' },
      { char: '😴', name: 'sleepy' },
      { char: '😎', name: 'cool' },
      { char: '🥳', name: 'partying' },
      { char: '👀', name: 'eyes' },
      { char: '🤯', name: 'mindBlown' },
    ],
  },
  {
    group: 'gestures',
    emojis: [
      { char: '👍', name: 'thumbsUp' },
      { char: '👎', name: 'thumbsDown' },
      { char: '👏', name: 'clap' },
      { char: '👋', name: 'wave' },
      { char: '🙌', name: 'raisedHands' },
      { char: '🙏', name: 'pray' },
      { char: '👌', name: 'ok' },
      { char: '💪', name: 'muscle' },
      { char: '☝️', name: 'pointUp' },
      { char: '🤝', name: 'handshake' },
      { char: '🤞', name: 'crossedFingers' },
      { char: '🫡', name: 'salute' },
    ],
  },
  {
    group: 'symbols',
    emojis: [
      { char: '❤️', name: 'heart' },
      { char: '🔥', name: 'fire' },
      { char: '✨', name: 'sparkles' },
      { char: '🎉', name: 'tada' },
      { char: '🚀', name: 'rocket' },
      { char: '✅', name: 'check' },
      { char: '❌', name: 'cross' },
      { char: '⚠️', name: 'warning' },
      { char: '❓', name: 'question' },
      { char: '💯', name: 'hundred' },
      { char: '⭐', name: 'star' },
      { char: '💡', name: 'bulb' },
      { char: '☕', name: 'coffee' },
      { char: '🐛', name: 'bug' },
      { char: '⏳', name: 'hourglass' },
      { char: '📌', name: 'pin' },
      { char: '📝', name: 'memo' },
      { char: '🔒', name: 'lock' },
    ],
  },
];

const byChar = new Map(emojiGroups.flatMap((g) => g.emojis).map((e) => [e.char, e]));

/** The picker's entry for a character, if it offers one. */
export function emojiOf(char: string): Emoji | undefined {
  return byChar.get(char);
}

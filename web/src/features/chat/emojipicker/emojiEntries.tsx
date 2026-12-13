// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CustomEmojiImage, type CustomEmoji, useCustomEmoji } from './customEmoji';
import { searchShortCodes, useShortCodes } from './shortcodes';
import './emoji.css';

const shown = 8;

/** An emoji a `:name` completion offers. */
export interface EmojiEntry {
  key: string;
  /** What taking it writes: the emoji itself, or a custom one's `:name:`. */
  text: string;
  name: string;
  custom?: CustomEmoji;
}

/** The emoji whose names hold `query`: the workspace's custom emoji
 * first, then the standard ones by short code, at most eight. */
export function useEmojiEntries(query: string | undefined): EmojiEntry[] {
  const codes = useShortCodes();
  const custom = useCustomEmoji();
  if (query === undefined) return [];
  const own: EmojiEntry[] = custom
    .filter((e) => e.name.includes(query))
    .slice(0, shown)
    .map((e) => ({ key: `custom-${e.name}`, text: `:${e.name}:`, name: e.name, custom: e }));
  const standard: EmojiEntry[] = codes
    ? searchShortCodes(codes, query, shown).map((m) => ({
        key: `${m.char}-${m.name}`,
        text: m.char,
        name: m.name,
      }))
    : [];
  return [...own, ...standard].slice(0, shown);
}

/** An entry's emoji, beside its name in the list. */
export function EmojiEntryGlyph({ entry }: { entry: EmojiEntry }) {
  return entry.custom ? (
    <CustomEmojiImage emoji={entry.custom} decorative />
  ) : (
    <span className="emoji-option-glyph" aria-hidden>
      {entry.text}
    </span>
  );
}

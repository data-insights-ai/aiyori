// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Pressable } from '@data-insights-ai/ui';
import { type KeyboardEvent, type RefObject, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { type CustomEmoji, customEmojiName, CustomEmojiImage } from './customEmoji';
import { type Emoji, emojiOf } from './emojis';
import { nextCell } from './gridKeys';

const columns = 8;

export interface EmojiGroup {
  id: string;
  label: string;
  emojis: Emoji[];
}

/**
 * The picker's emoji in labelled groups. One emoji is in the tab order;
 * the arrow keys move between all of them, Home and End to the ends,
 * Enter or Space picks. `focusFirst` lets the search field hand the focus
 * over with the down arrow.
 */
export function EmojiGrid({
  groups,
  onPick,
  gridRef,
}: {
  groups: EmojiGroup[];
  onPick: (emoji: string) => void;
  gridRef: RefObject<HTMLDivElement | null>;
}) {
  const { t } = useTranslation();
  const [active, setActive] = useState(0);
  const all = groups.flatMap((g) => g.emojis);
  const cells = useRef<(HTMLButtonElement | null)[]>([]);
  const current = Math.min(active, Math.max(all.length - 1, 0));

  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const to = nextCell(current, all.length, event.key, columns);
    if (to === undefined) return;
    event.preventDefault();
    setActive(to);
    cells.current[to]?.focus();
  };

  let index = 0;
  return (
    <div className="emoji-grid" ref={gridRef} onKeyDown={onKeyDown}>
      {groups.map((g) => (
        <div key={g.id} role="group" aria-labelledby={`emoji-group-${g.id}`}>
          <h3 className="emoji-group-label" id={`emoji-group-${g.id}`}>
            {g.label}
          </h3>
          <div className="emoji-cells">
            {g.emojis.map((e) => {
              const i = index++;
              const name = e.custom
                ? e.char
                : t(`emoji.${e.name}`, { defaultValue: e.label ?? e.char });
              return (
                <Pressable
                  layout="block"
                  key={e.char}
                  ref={(node) => {
                    cells.current[i] = node;
                  }}
                  className="emoji-cell"
                  tabIndex={i === current ? 0 : -1}
                  aria-label={name}
                  title={name}
                  onFocus={() => {
                    setActive(i);
                  }}
                  onClick={() => {
                    onPick(e.char);
                  }}
                >
                  <span aria-hidden>
                    {e.custom ? <CustomEmojiImage emoji={e.custom} decorative /> : e.char}
                  </span>
                </Pressable>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

/** Recent emoji as picker entries; a custom one shows its image, and one
 * the picker does not offer (a custom one since deleted) is named by itself. */
export function asEmoji(chars: string[], custom: Map<string, CustomEmoji>): Emoji[] {
  return chars.map((char) => {
    const image = custom.get(customEmojiName(char) ?? '');
    return image ? customEntry(image) : (emojiOf(char) ?? { char, name: char });
  });
}

/** A custom emoji as a picker entry, named and picked as `:name:`. */
export function customEntry(e: CustomEmoji): Emoji {
  const char = `:${e.name}:`;
  return { char, name: char, custom: e };
}

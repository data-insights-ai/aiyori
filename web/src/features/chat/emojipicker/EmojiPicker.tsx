// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Flyout, FlyoutTrigger, SearchField } from '@data-insights-ai/ui';
import { type ReactNode, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { asEmoji, customEntry, type EmojiGroup, EmojiGrid } from './EmojiGrid';
import { emojiGroups } from './emojis';
import { recentEmoji, rememberEmoji } from './recentEmoji';
import { searchShortCodes, useShortCodes } from './shortcodes';
import { ToolButton } from '../../../ui/composerTools';
import './emoji.css';
import { useCustomEmoji, useEmojiByName } from './customEmoji';

/**
 * A button that opens the emoji picker: a search field and the emoji in
 * groups, recent ones first, then the workspace's custom emoji, then a
 * short work-chat set; a search also finds every standard emoji by its
 * short code. Used for reactions and in the composer. The panel opens in
 * the top layer beside the button, inside the viewport (the design
 * system's Flyout).
 * Picking closes it and returns the focus to the button.
 */
export function EmojiPicker({
  label,
  title,
  icon,
  onPick,
}: {
  /** The button's name: "Add a reaction", "Insert an emoji". */
  label: string;
  /** The panel's heading. */
  title: string;
  icon: ReactNode;
  onPick: (emoji: string) => void;
}) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const pick = (emoji: string) => {
    setOpen(false);
    onPick(emoji);
    trigger.current?.focus();
  };
  return (
    <span className="emoji-picker-anchor">
      <Flyout id={id} title={title} open={open} onOpenChange={setOpen}>
        <FlyoutTrigger>
          <ToolButton
            ref={trigger}
            label={label}
            icon={icon}
            aria-expanded={open}
            aria-controls={id}
            onClick={() => {
              setOpen(!open);
            }}
          />
        </FlyoutTrigger>
        {open && <EmojiSearch onPick={pick} />}
      </Flyout>
    </span>
  );
}

/** The emoji picker's body, the search field and the emoji it leaves: in
 * the reactions' panel, and the Emoji tab of the composer's picker.
 * Picking one remembers it as recent. The panel around it gives its
 * search field the focus as it opens, at a desk. */
export function EmojiSearch({ onPick }: { onPick: (emoji: string) => void }) {
  const { t } = useTranslation();
  const [query, setQuery] = useState('');
  const grid = useRef<HTMLDivElement>(null);
  const groups = useGroups(query);
  const pick = (emoji: string) => {
    rememberEmoji(emoji);
    onPick(emoji);
  };

  return (
    <div className="emoji-picker">
      <SearchField
        label={t('reactions.search')}
        placeholder={t('reactions.search')}
        shortcut=""
        value={query}
        onChange={(event) => {
          setQuery(event.target.value);
        }}
        onKeyDown={(event) => {
          if (event.key === 'Enter') {
            const first = groups[0]?.emojis[0];
            if (first) {
              event.preventDefault();
              pick(first.char);
            }
          }
          if (event.key !== 'ArrowDown') return;
          event.preventDefault();
          grid.current?.querySelector<HTMLButtonElement>('button[tabindex="0"]')?.focus();
        }}
      />
      {groups.length === 0 ? (
        <p className="emoji-none" role="status">
          {t('reactions.none')}
        </p>
      ) : (
        <EmojiGrid groups={groups} onPick={pick} gridRef={grid} />
      )}
    </div>
  );
}

/** The groups to show: every group with the emoji whose name matches the
 * query, in the reader's language or in English, then every other
 * standard emoji whose short code holds it; without a query, the recent
 * ones first, then the workspace's custom emoji. */
function useGroups(query: string): EmojiGroup[] {
  const { t } = useTranslation();
  const q = query.trim().toLowerCase();
  const matches = (name: string) =>
    q === '' || t(`emoji.${name}`).toLowerCase().includes(q) || name.toLowerCase().includes(q);
  const byName = useEmojiByName();
  const codes = useShortCodes();
  const custom = useCustomEmoji()
    .filter((e) => q === '' || e.name.includes(q))
    .map(customEntry);
  const recent = q === '' ? asEmoji(recentEmoji(), byName) : [];
  const groups = emojiGroups.map((g) => ({
    id: g.group,
    label: t(`reactions.group.${g.group}`),
    emojis: g.emojis.filter((e) => matches(e.name)),
  }));
  const shown = new Set(groups.flatMap((g) => g.emojis.map((e) => e.char)));
  const more =
    q.length >= 2 && codes
      ? searchShortCodes(codes, q.replaceAll(' ', '_'), 48)
          .filter((m) => !shown.has(m.char))
          .map((m) => ({ char: m.char, name: m.name, label: `:${m.name}:` }))
      : [];
  return [
    { id: 'recent', label: t('reactions.group.recent'), emojis: recent },
    { id: 'custom', label: t('reactions.group.custom'), emojis: custom },
    ...groups,
    { id: 'more', label: t('reactions.group.more'), emojis: more },
  ].filter((g) => g.emojis.length > 0);
}

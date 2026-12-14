// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { TabPanel, Tabs } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { FaceSlightlySmiling } from 'lucide-react';
import { useCallback, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { PickerTab } from '../../slots';
import { EmojiSearch } from '../emojipicker';
import { useMe } from '../../identity';
import { ComposerPanel, focusFieldAfter } from './ComposerPanel';
import './composer.css';

/**
 * The smiley in the composer's pill: one picker with the tabs Emoji and
 * what the actions add (GIF while GIF search is on), as WhatsApp has it,
 * at a desk beside it and on a phone in a sheet (ComposerPanel). It opens
 * on the tab used last, which this browser keeps for each person. An
 * emoji goes into the text at the caret; a tab's panel does its own work
 * (a GIF is posted). Either closes the picker, and the text takes the
 * focus back.
 */
export function ComposerPicker({
  editor,
  tabs,
}: {
  editor: Editor | undefined;
  tabs: readonly PickerTab[];
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const label = t(tabs.length > 0 ? 'chat.composer.picker' : 'chat.format.emoji');
  const done = useCallback(() => {
    setOpen(false);
    focusFieldAfter(editor);
  }, [editor]);
  return (
    <ComposerPanel
      label={label}
      icon={<FaceSlightlySmiling aria-hidden />}
      className="composer-picker"
      open={open}
      onOpenChange={setOpen}
    >
      <PickerBody
        label={label}
        tabs={tabs}
        onEmoji={(emoji) => {
          editor?.chain().focus().insertContent(emoji).run();
          done();
        }}
        done={done}
      />
    </ComposerPanel>
  );
}

/** The tabs and the chosen one's panel; Emoji alone without a tablist. */
function PickerBody({
  label,
  tabs,
  onEmoji,
  done,
}: {
  label: string;
  tabs: readonly PickerTab[];
  onEmoji: (emoji: string) => void;
  done: () => void;
}) {
  const { t } = useTranslation();
  const prefix = useId();
  const me = useMe().data?.id ?? '';
  const [opened] = useState(() => lastTab(me));
  const [tab, setTab] = useState(() => (tabs.some((x) => x.id === opened) ? opened : 'emoji'));
  // At a desk the panel gives the search of the tab it opened on the
  // focus; on a phone the sheet opens on its title, so the keyboard stays
  // away until one taps the search.
  const emoji = <EmojiSearch onPick={onEmoji} />;
  if (tabs.length === 0) return emoji;
  return (
    <div className="composer-picker-tabs">
      <Tabs
        label={label}
        idPrefix={prefix}
        value={tab}
        onChange={(next) => {
          setTab(next);
          keepTab(me, next);
        }}
        items={[
          { value: 'emoji', label: t('chat.composer.emojiTab') },
          ...tabs.map((x) => ({ value: x.id, label: x.label })),
        ]}
      />
      {/* The chosen tab's panel only: TabPanel shows what it is given. */}
      <TabPanel key={tab} value={tab} idPrefix={prefix} fill>
        {tab === 'emoji' ? emoji : tabs.find((x) => x.id === tab)?.panel({ done })}
      </TabPanel>
    </div>
  );
}

const key = (me: string) => `aiyori.pickerTab.${me}`;

/** The tab this person used last in this browser. A convenience only:
 * without storage the picker opens on Emoji. */
function lastTab(me: string): string {
  try {
    return localStorage.getItem(key(me)) ?? 'emoji';
  } catch {
    return 'emoji';
  }
}

function keepTab(me: string, tab: string) {
  try {
    localStorage.setItem(key(me), tab);
  } catch {
    // Without storage the picker opens on Emoji next time.
  }
}

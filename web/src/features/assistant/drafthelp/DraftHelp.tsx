// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Menu, MenuDivider, MenuGroup, MenuItem } from '@data-insights-ai/ui';
import { Sparkles } from 'lucide-react';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import type { Assistant } from '..';
import { ToolButton, useToolDone } from '../../../ui/composerTools';
import { InstructionDialog } from './InstructionDialog';
import type { Ask } from './useDraftRevision';
import './drafthelp.css';

type Preset = NonNullable<components['schemas']['DraftRevisionRequest']['preset']>;

/** The presets that change the draft in its own language, in the menu's order. */
const presets: Exclude<Preset, 'translate'>[] = [
  'improve',
  'fixSpelling',
  'shorter',
  'formal',
  'friendly',
  'markdown',
];

/** The languages a draft translates into: the app's own. */
const languages = ['en', 'de', 'es'] as const;

/**
 * Draft help, "Revise with assistant…" in the composer's "+": a menu of what the person's
 * assistant does with the draft (improve it, fix spelling and grammar,
 * make it shorter, more formal or friendlier, format it as Markdown,
 * translate it) and "Your own instruction…", which asks for one in a
 * dialog. With a calendar connected, "Ask your calendar…" asks for a
 * question to it ("do I have time Tuesday afternoon?"), whose answer the
 * assistant writes from the person's free and busy times; it is the one
 * entry while the draft is empty. With several assistants the person may
 * use, the menu lets them choose one. `off` says why it does nothing here
 * (an empty draft, assistants off): the icon is then
 * muted, describes why, and pressed has `onOff` say it under the text,
 * where a screen reader reads it too.
 */
export function DraftHelp({
  assistants,
  chosen,
  onChoose,
  off,
  onOff,
  busy,
  onAsk,
  calendar,
  empty,
}: {
  assistants: readonly Assistant[];
  chosen: string;
  onChoose: (assistantId: string) => void;
  off: string | undefined;
  onOff: (reason: string) => void;
  busy: boolean;
  onAsk: (ask: Ask) => void;
  /** The person connected a calendar their assistant may read. */
  calendar: boolean;
  /** The draft is empty: only the calendar may be asked. */
  empty: boolean;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [writing, setWriting] = useState<'own' | 'calendar'>();
  const label = t('assistants.draftHelp.button');
  const done = useToolDone();
  const writeAs = (w: 'own' | 'calendar') => {
    setOpen(false);
    setWriting(w);
  };
  const ask = (a: Ask) => {
    setOpen(false);
    onAsk({ ...a, assistantId: chosen });
    done();
  };
  if (off !== undefined) return <OffButton label={label} off={off} onOff={onOff} />;
  return (
    <>
      <Menu
        open={open}
        onOpenChange={setOpen}
        label={t('assistants.draftHelp.menu')}
        align="end"
        trigger={(props) => (
          <ToolButton {...props} label={label} icon={<Sparkles aria-hidden />} loading={busy} />
        )}
      >
        {!empty && (
          <AskItems
            onAsk={ask}
            onOwn={() => {
              writeAs('own');
            }}
          />
        )}
        {calendar && (
          <CalendarItem
            onAsk={() => {
              writeAs('calendar');
            }}
          />
        )}
        <AssistantItems assistants={assistants} chosen={chosen} onChoose={onChoose} />
      </Menu>
      {writing && (
        <WritingDialog
          calendar={writing === 'calendar'}
          onClose={() => {
            setWriting(undefined);
          }}
          onAsk={(a) => {
            setWriting(undefined);
            ask(a);
          }}
        />
      )}
    </>
  );
}

/** The person's own instruction, or their question to the calendar. In a
 * portal: the composer is a form, and a form inside a form submits the
 * outer one. */
function WritingDialog({
  calendar,
  onClose,
  onAsk,
}: {
  calendar: boolean;
  onClose: () => void;
  onAsk: (ask: Ask) => void;
}) {
  return createPortal(
    <InstructionDialog
      calendar={calendar}
      onClose={onClose}
      onAsk={(instruction) => {
        onAsk(calendar ? { instruction, context: ['calendar'] } : { instruction });
      }}
    />,
    document.body,
  );
}

/** What the menu asks: the presets, the languages and the person's own
 * instruction. */
function AskItems({ onAsk, onOwn }: { onAsk: (ask: Ask) => void; onOwn: () => void }) {
  const { t, i18n } = useTranslation();
  const languageName = new Intl.DisplayNames([i18n.language], { type: 'language' });
  const item = (key: string, label: string, ask: () => void) => (
    <MenuItem key={key} onSelect={ask}>
      {label}
    </MenuItem>
  );
  return (
    <>
      <MenuGroup label={t('assistants.draftHelp.menu')}>
        {presets.map((preset) =>
          item(preset, t(`assistants.draftHelp.preset.${preset}`), () => {
            onAsk({ preset });
          }),
        )}
      </MenuGroup>
      <MenuGroup label={t('assistants.draftHelp.translate')}>
        {languages.map((language) =>
          item(language, languageName.of(language) ?? language, () => {
            onAsk({ preset: 'translate', language });
          }),
        )}
      </MenuGroup>
      <MenuDivider />
      {item('own', t('assistants.draftHelp.own'), onOwn)}
    </>
  );
}

/** "Ask your calendar…": a question to it rather than a revision. */
function CalendarItem({ onAsk }: { onAsk: () => void }) {
  const { t } = useTranslation();
  return <MenuItem onSelect={onAsk}>{t('assistants.draftHelp.calendar.ask')}</MenuItem>;
}

/** With several assistants the person may use, which one revises. */
function AssistantItems({
  assistants,
  chosen,
  onChoose,
}: {
  assistants: readonly Assistant[];
  chosen: string;
  onChoose: (assistantId: string) => void;
}) {
  const { t } = useTranslation();
  if (assistants.length < 2) return null;
  return (
    <MenuGroup label={t('assistants.draftHelp.assistant')}>
      {assistants.map((a) => (
        <MenuItem
          key={a.id}
          checked={a.id === chosen}
          onSelect={() => {
            onChoose(a.id);
          }}
        >
          {a.displayName}
        </MenuItem>
      ))}
    </MenuGroup>
  );
}

/** The icon where draft help does nothing: muted, describing why, and
 * pressed, saying it under the text. */
function OffButton({
  label,
  off,
  onOff,
}: {
  label: string;
  off: string;
  onOff: (reason: string) => void;
}) {
  const done = useToolDone();
  return (
    <ToolButton
      className="draft-help-off"
      label={label}
      icon={<Sparkles aria-hidden />}
      title={off}
      onClick={() => {
        onOff(off);
        done();
      }}
    />
  );
}

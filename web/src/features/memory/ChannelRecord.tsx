// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  EmptyState,
  Loading,
  Panel,
  RecordActions,
  RecordDetail,
  Stack,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { RecordRow, useOpened } from '../../ui/lists/collection';
import { ErrorText } from '../../ui/ErrorText';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { ConfirmButton, EntryRecord, useEntryFacts, useMayKeep } from './EntryRecord';
import { type ChannelEntry, useChannelEntries } from './queries';

/** Rows of entries, each opening its entry, whose actions may move it out
 * of `items`: it stays open while it is in `all`. */
export function EntryRows({
  items,
  all = items,
}: {
  items: readonly ChannelEntry[];
  all?: readonly ChannelEntry[];
}) {
  const [editing, setEditing] = useState<Editing>(null);
  const opened = useOpened<string>();
  const open = all.find((e) => e.id === opened.opened);
  const edit = (entry: ChannelEntry) => (mode: EntryMode) => {
    opened.close();
    setEditing({ entry, mode });
  };
  return (
    <>
      {items.map((e) => (
        <EntryRow
          key={e.id}
          entry={e}
          onOpen={() => {
            opened.open(e.id);
          }}
          onEdit={edit(e)}
        />
      ))}
      {/* Beside what shows the rows: a document's text would take the keys. */}
      {createPortal(
        <>
          {open && <EntryRecord entry={open} onEdit={edit(open)} onClose={opened.close} />}
          {editing && (
            <EntryDialog
              entry={editing.entry}
              mode={editing.mode}
              onClose={() => {
                setEditing(null);
              }}
            />
          )}
        </>,
        document.body,
      )}
    </>
  );
}

type Editing = { entry: ChannelEntry; mode: EntryMode } | null;

/**
 * A channel's record: the proposals, waiting for a person to confirm,
 * edit or reject each, then the decisions, open questions and action
 * items in effect: confirmed ones, and those automation wrote where the
 * channel acts, marked with who wrote them. A row opens its entry
 * (`EntryRecord`), where its actions are; only a proposal's Confirm stays
 * in the row. Who may post in the channel keeps it; the API refuses
 * anyone else.
 */
export function ChannelRecord({ channelId }: { channelId: string }) {
  const { t } = useTranslation();
  const entries = useChannelEntries(channelId);
  const items = entries.data ?? [];
  // What counts: confirmed entries, and automation's where the channel acts.
  const inEffect = items.filter((e) => e.inEffect);
  const sections = [
    {
      title: t('memory.record.proposed'),
      empty: t('memory.record.emptyProposed'),
      emptyBody: t('memory.record.emptyProposedBody'),
      items: items.filter((e) => !e.inEffect),
    },
    {
      title: t('memory.record.decisions'),
      empty: t('memory.record.emptyDecisions'),
      emptyBody: t('memory.record.emptyDecisionsBody'),
      items: inEffect.filter((e) => e.kind === 'decision'),
    },
    {
      title: t('memory.record.questions'),
      empty: t('memory.record.emptyQuestions'),
      emptyBody: t('memory.record.emptyQuestionsBody'),
      items: inEffect.filter((e) => e.kind === 'question'),
    },
    {
      title: t('memory.record.actionItems'),
      empty: t('memory.record.emptyActionItems'),
      emptyBody: t('memory.record.emptyActionItemsBody'),
      items: inEffect.filter((e) => e.kind === 'actionItem'),
    },
  ];
  return (
    <Stack gap={16}>
      <p>{t('memory.record.intro')}</p>
      <ErrorText error={entries.error} />
      {entries.isPending && <Loading label={t('ui.loading')} />}
      {entries.isSuccess &&
        sections.map((s) => (
          <Panel key={s.title} title={s.title} heading={3}>
            {s.items.length === 0 && <EmptyState title={s.empty} body={s.emptyBody} />}
            <EntryRows items={s.items} all={items} />
          </Panel>
        ))}
    </Stack>
  );
}

/** One entry's row: its words open it; a proposal keeps Confirm in the
 * row, everything else is in the entry. */
function EntryRow({
  entry: e,
  onOpen,
  onEdit,
}: {
  entry: ChannelEntry;
  onOpen: () => void;
  onEdit: (mode: EntryMode) => void;
}) {
  const detail = useEntryFacts(e).join(' · ');
  const keeps = useMayKeep(e.channelId);
  return (
    <RecordRow title={e.text} onOpen={onOpen}>
      <RecordDetail>{detail}</RecordDetail>
      {keeps && !e.inEffect && (
        <RecordActions>
          <ConfirmButton entry={e} onEdit={onEdit} />
        </RecordActions>
      )}
    </RecordRow>
  );
}

/** The record as a tab of a conversation's details. */
export function ChannelRecordTab({ channel }: { channel: { id: string } }) {
  return <ChannelRecord channelId={channel.id} />;
}

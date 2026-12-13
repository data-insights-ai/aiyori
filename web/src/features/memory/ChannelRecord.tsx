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
import { useTranslation } from 'react-i18next';

import { RecordRow, useOpened } from '../../ui/lists/collection';
import { ErrorText } from '../../ui/ErrorText';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { ConfirmButton, EntryRecord, useEntryFacts } from './EntryRecord';
import { type ChannelEntry, useChannelEntries } from './queries';

type Editing = { entry: ChannelEntry; mode: EntryMode } | null;

/**
 * A channel's record: what assistants proposed, waiting for a person to
 * confirm, edit or reject each, then the confirmed decisions, open
 * questions and action items. A row opens its entry (`EntryRecord`),
 * where its actions are; only a proposal's Confirm stays in the row. Who may post in the channel keeps it; the
 * API refuses anyone else.
 */
export function ChannelRecord({ channelId }: { channelId: string }) {
  const { t } = useTranslation();
  const entries = useChannelEntries(channelId);
  const [editing, setEditing] = useState<Editing>(null);
  const opened = useOpened<string>();
  const items = entries.data ?? [];
  const open = items.find((e) => e.id === opened.opened);
  const edit = (entry: ChannelEntry) => (mode: EntryMode) => {
    opened.close();
    setEditing({ entry, mode });
  };
  const confirmed = items.filter((e) => e.state === 'confirmed');
  const sections = [
    {
      title: t('memory.record.proposed'),
      empty: t('memory.record.emptyProposed'),
      emptyBody: t('memory.record.emptyProposedBody'),
      items: items.filter((e) => e.state === 'proposed'),
    },
    {
      title: t('memory.record.decisions'),
      empty: t('memory.record.emptyDecisions'),
      emptyBody: t('memory.record.emptyDecisionsBody'),
      items: confirmed.filter((e) => e.kind === 'decision'),
    },
    {
      title: t('memory.record.questions'),
      empty: t('memory.record.emptyQuestions'),
      emptyBody: t('memory.record.emptyQuestionsBody'),
      items: confirmed.filter((e) => e.kind === 'question'),
    },
    {
      title: t('memory.record.actionItems'),
      empty: t('memory.record.emptyActionItems'),
      emptyBody: t('memory.record.emptyActionItemsBody'),
      items: confirmed.filter((e) => e.kind === 'actionItem'),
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
            {s.items.map((e) => (
              <EntryRow
                key={e.id}
                entry={e}
                onOpen={() => {
                  opened.open(e.id);
                }}
                onEdit={edit(e)}
              />
            ))}
          </Panel>
        ))}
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
    </Stack>
  );
}

/** One entry's row: its words open it; a proposal keeps Confirm in the
 * row, everything else is in the record. */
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
  return (
    <RecordRow title={e.text} onOpen={onOpen}>
      <RecordDetail>{detail}</RecordDetail>
      {e.state === 'proposed' && (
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

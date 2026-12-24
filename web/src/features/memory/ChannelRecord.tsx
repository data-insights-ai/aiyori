// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  EmptyState,
  Loading,
  Panel,
  RecordActions,
  RecordDetail,
  Stack,
} from '@data-insights-ai/ui';
import { useSearch } from '@tanstack/react-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { RecordRow, useOpened } from '../../ui/lists/collection';
import { ErrorText } from '../../ui/ErrorText';
import { useMe } from '../identity';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { ConfirmButton, EntryRecord, useEntryFacts, useMayKeep } from './EntryRecord';
import { type ChannelEntry, useChannelEntries } from './queries';

type Editing = { entry: ChannelEntry; mode: EntryMode } | null;

/**
 * A channel's record: the proposals, waiting for a person to confirm,
 * edit or reject each, then the decisions, open questions and action
 * items in effect: confirmed ones, and those automation wrote where the
 * channel acts, marked with who wrote them. A row opens its entry
 * (`EntryRecord`), where its actions are; only a proposal's Confirm stays
 * in the row. Who may post in the channel keeps it; the API refuses
 * anyone else. A guest sees only what is in effect. `item` is the entry to
 * open first.
 */
export function ChannelRecord({
  channelId,
  item,
}: {
  channelId: string;
  item?: string | undefined;
}) {
  const { t } = useTranslation();
  const entries = useChannelEntries(channelId);
  const [editing, setEditing] = useState<Editing>(null);
  const opened = useOpened(item);
  const me = useMe().data;
  const guest = me?.role === 'guest';
  const items = (entries.data ?? []).filter((e) => e.inEffect || !guest);
  const open = items.find((e) => e.id === opened.opened);
  const edit = (entry: ChannelEntry) => (mode: EntryMode) => {
    opened.close();
    setEditing({ entry, mode });
  };
  const sections = useSections(items, guest);
  return (
    <Stack gap={16}>
      <p>{t('memory.record.intro')}</p>
      <ErrorText error={entries.error} />
      {(entries.isPending || !me) && <Loading label={t('ui.loading')} />}
      {entries.isSuccess &&
        me &&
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
      {me && open && <EntryRecord entry={open} onEdit={edit(open)} onClose={opened.close} />}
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

/** The record's panels: what waits, for a guest left out, then what counts. */
function useSections(items: ChannelEntry[], guest: boolean) {
  const { t } = useTranslation();
  // What counts: confirmed entries, and automation's where the channel acts.
  const inEffect = items.filter((e) => e.inEffect);
  const proposed = {
    title: t('memory.record.proposed'),
    empty: t('memory.record.emptyProposed'),
    emptyBody: t('memory.record.emptyProposedBody'),
    items: items.filter((e) => !e.inEffect),
  };
  return [
    ...(guest ? [] : [proposed]),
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

/** The record as a tab of a conversation's details, with the entry open
 * that a search result leads to. */
export function ChannelRecordTab({ channel }: { channel: { id: string } }) {
  const { item } = useSearch({ strict: false });
  return <ChannelRecord key={item} channelId={channel.id} item={item} />;
}

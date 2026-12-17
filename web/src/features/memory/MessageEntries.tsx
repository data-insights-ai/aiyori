// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { type Message, useChannel } from '../chat';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { ConfirmButton, useEntryFacts, useMayKeep } from './EntryRecord';
import { type ChannelEntry, useAutomationEntries, useDeleteEntry } from './queries';

/**
 * Under a message, the entries of the record that an assistant or a
 * workflow wrote from it (ADR 0038, "Autonomy"), each marked with who
 * wrote it and whether it counts, with what whoever may post there does
 * with it: confirm or reject a proposal, undo one in effect. The channel's
 * such entries are one listing, newest first; a message older than the
 * oldest loaded pages it further back, never a request of its own.
 * channel-entries.changed refreshes it. A direct or an end-to-end
 * encrypted conversation has none.
 */
export function MessageEntries({ message }: { message: Message }) {
  const channel = useChannel(message.channelId).data;
  const recordable =
    channel !== undefined && channel.kind !== 'direct' && !channel.encrypted && !message.deleted;
  const listing = useAutomationEntries(message.channelId, recordable);
  const items = listing.data?.pages.flatMap((p) => p.items) ?? [];
  // An entry is written after its message: one older than the oldest
  // loaded entry may have entries on the next page.
  const oldest = items.at(-1);
  const further =
    recordable &&
    listing.hasNextPage &&
    oldest !== undefined &&
    Date.parse(message.createdAt) < Date.parse(oldest.createdAt);
  const { fetchNextPage, isFetchingNextPage } = listing;
  useEffect(() => {
    // Every older message asks; the one page in flight serves them all.
    if (further && !isFetchingNextPage) void fetchNextPage({ cancelRefetch: false });
  }, [further, isFetchingNextPage, fetchNextPage]);
  const here = items.filter((e) => e.messageId === message.id);
  if (!recordable || here.length === 0) return null;
  return <Entries entries={here} />;
}

function Entries({ entries }: { entries: ChannelEntry[] }) {
  const { t } = useTranslation();
  // The newest listing gives them newest first; they read in order.
  const ordered = [...entries].sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt));
  return (
    <ul className="link-cards" aria-label={t('memory.message.label')}>
      {ordered.map((e) => (
        <MessageEntry key={e.id} entry={e} />
      ))}
    </ul>
  );
}

function MessageEntry({ entry: e }: { entry: ChannelEntry }) {
  const { t } = useTranslation();
  // The record shows a proposal under its heading; here the line says it.
  const facts = useEntryFacts(e);
  const detail = (e.inEffect ? facts : [...facts, t('memory.record.proposed')]).join(' · ');
  const keeps = useMayKeep(e.channelId);
  const [editing, setEditing] = useState<EntryMode>();
  return (
    <li className="link-card message-entry">
      <div className="link-card-text">
        <span>{e.text}</span>
        <span className="message-entry-detail">{detail}</span>
        {e.foreignInput?.length ? (
          <span className="message-entry-detail">
            {t('memory.foreign.short')}:{' '}
            {e.foreignInput.map((f, i) => (
              <span key={f.value}>
                {i > 0 && ', '}
                <code className="foreign-value">{f.value}</code>
              </span>
            ))}
          </span>
        ) : null}
      </div>
      {keeps && <EntryActions entry={e} onEdit={setEditing} />}
      {editing && (
        <EntryDialog
          entry={e}
          mode={editing}
          onClose={() => {
            setEditing(undefined);
          }}
        />
      )}
    </li>
  );
}

/** A proposal's Confirm and Reject, an unconfirmed entry in effect's
 * Undo; a confirmed entry is changed in the record. Each names its entry. */
function EntryActions({
  entry: e,
  onEdit,
}: {
  entry: ChannelEntry;
  onEdit: (mode: EntryMode) => void;
}) {
  const { t } = useTranslation();
  const remove = useDeleteEntry(e.channelId);
  if (e.state === 'confirmed') return null;
  const label = e.inEffect ? 'undo' : 'reject';
  return (
    <div>
      <Toolbar>
        {!e.inEffect && <ConfirmButton entry={e} onEdit={onEdit} />}
        <Button
          size="sm"
          variant="secondary"
          className="entry-action"
          aria-label={t(`memory.record.${label}Named`, { name: e.text })}
          loading={remove.isPending}
          onClick={() => {
            remove.mutate(e.id);
          }}
        >
          {t(`memory.record.${label}`)}
        </Button>
      </Toolbar>
      <ErrorText error={remove.error} />
    </div>
  );
}

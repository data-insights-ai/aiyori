// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import type { Message } from '../chat';
import { EntryDialog, type EntryMode } from './EntryDialog';
import { ConfirmButton, useEntryFacts } from './EntryRecord';
import './messageEntries.css';
import { type ChannelEntry, useChannelEntries, useDeleteEntry } from './queries';

const byAutomation = (e: ChannelEntry) => e.by?.kind === 'assistant' || e.by?.kind === 'workflow';

/**
 * Under a message, the entries of the record that an assistant or a
 * workflow wrote from it (ADR 0038, "Autonomy"), each marked with who
 * wrote it and whether it counts, with what a person does with it there:
 * confirm or reject a proposal, undo one in effect. The channel's record
 * is one query, which channel-entries.changed refreshes; an end-to-end
 * encrypted channel keeps none.
 */
export function MessageEntries({ message }: { message: Message }) {
  if (message.deleted || message.ciphertext !== undefined) return null;
  return <Entries message={message} />;
}

function Entries({ message }: { message: Message }) {
  const { t } = useTranslation();
  const entries = useChannelEntries(message.channelId);
  const here = (entries.data ?? []).filter((e) => e.messageId === message.id && byAutomation(e));
  if (here.length === 0) return null;
  return (
    <ul className="link-cards" aria-label={t('memory.message.label')}>
      {here.map((e) => (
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
                <code>{f.value}</code>
              </span>
            ))}
          </span>
        ) : null}
      </div>
      <EntryActions entry={e} onEdit={setEditing} />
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

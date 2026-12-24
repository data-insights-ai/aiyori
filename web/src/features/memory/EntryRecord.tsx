// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, Toolbar } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { DangerPanel, SideDialog } from '../../ui/page/dialogs';
import { zoned } from '../../ui/when';
import { ErrorText } from '../../ui/ErrorText';
import { useChannel } from '../chat';
import { voiceIn } from '../chat/channels';
import { ForeignInput } from '../notify';
import { useMe } from '../identity';
import { useTimeZone } from '../people';
import { useNames } from '../people/directory';
import { useBy } from './Automation';
import type { EntryMode } from './EntryDialog';
import { type ChannelEntry, useDeleteEntry, useSaveEntry } from './queries';
import './record.css';

/** An entry's facts, to read in a line: what kind, who and when for an
 * action item, whether it is closed, who proposed it (automation by its
 * name), and whether an entry in effect waits for a person's mark. */
export function useEntryFacts(e: ChannelEntry): string[] {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const name = useNames();
  const by = useBy()(e);
  const parts = [t(`memory.kind.${e.kind}`)];
  if (e.ownerId)
    parts.push(
      t(e.kind === 'question' ? 'memory.record.asked' : 'memory.record.owner', {
        name: name(e.ownerId),
      }),
    );
  if (e.dueAt)
    parts.push(
      t('memory.record.due', {
        when: new Intl.DateTimeFormat(regional(i18n.language), {
          ...zoned(zone),
          dateStyle: 'medium',
        }).format(new Date(e.dueAt)),
      }),
    );
  if (e.closed)
    parts.push(t(e.kind === 'question' ? 'memory.record.answered' : 'memory.record.done'));
  if (e.closedBy) parts.push(t('memory.record.closedBy', { name: name(e.closedBy) }));
  if (by) parts.push(by);
  else if (e.state === 'proposed' && e.proposedBy)
    parts.push(t('memory.record.proposedBy', { name: name(e.proposedBy) }));
  if (e.inEffect && e.state === 'proposed') parts.push(t('memory.record.notConfirmed'));
  return parts;
}

/** Accepts a proposal, or confirms an entry automation put in effect
 * (docs/explanation/documents-and-polls.md): both mark it confirmed. An action item without an owner or
 * a day goes through the dialog, which asks for them. Its name holds the
 * entry's words, as the row's one action. */
export function ConfirmButton({
  entry: e,
  onEdit,
}: {
  entry: ChannelEntry;
  onEdit: (mode: EntryMode) => void;
}) {
  const { t } = useTranslation();
  const save = useSaveEntry(e.channelId);
  const incomplete = e.kind === 'actionItem' && (!e.ownerId || !e.dueAt);
  const mode = e.inEffect ? 'confirm' : 'accept';
  return (
    <>
      <Button
        size="sm"
        aria-label={t(`memory.record.${mode}Named`, { name: e.text })}
        loading={save.isPending}
        onClick={() => {
          if (incomplete) onEdit(mode);
          else save.mutate({ id: e.id, confirm: true, change: {} });
        }}
      >
        {t(`memory.record.${mode}`)}
      </Button>
      <ErrorText error={save.error} />
    </>
  );
}

/**
 * An entry opened from its row: its facts, and what a person may do with
 * it: accept, edit or reject a proposal, and see why one from foreign
 * input waits; confirm, edit, close or reopen and undo an entry
 * automation put in effect; edit, close or reopen and remove a confirmed
 * entry; go to the message it came from.
 */
export function EntryRecord({
  entry: e,
  onEdit,
  onClose,
}: {
  entry: ChannelEntry;
  onEdit: (mode: EntryMode) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  // The eyebrow names the kind; the lede says the rest.
  const detail = useEntryFacts(e).slice(1).join(' · ');
  const remove = useDeleteEntry(e.channelId);
  const keeps = useMayKeep(e.channelId);
  const guest = useMe().data?.role === 'guest';
  return (
    <SideDialog
      eyebrow={t(`memory.kind.${e.kind}`)}
      title={e.text}
      {...(detail ? { lede: detail } : {})}
      onClose={onClose}
    >
      <Stack gap={16}>
        <EntryActions entry={e} remove={remove} onEdit={onEdit} onClose={onClose} />
        {!guest && (
          <ForeignInput
            values={e.foreignInput?.map(({ value, from }) => ({
              value,
              from: from.map(({ kind, id }) => ({ kind, messageId: id })),
            }))}
          />
        )}
        {keeps && e.state === 'confirmed' && (
          <RemoveEntry entry={e} remove={remove} onRemoved={onClose} />
        )}
      </Stack>
    </SideDialog>
  );
}

/** The entry's toolbar. A proposal (not in effect) is accepted or
 * rejected; one automation put in effect is confirmed or undone at once,
 * since it counts already; a confirmed one is removed in the danger
 * panel. */
function EntryActions({
  entry: e,
  remove,
  onEdit,
  onClose,
}: {
  entry: ChannelEntry;
  remove: ReturnType<typeof useDeleteEntry>;
  onEdit: (mode: EntryMode) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const save = useSaveEntry(e.channelId);
  const keeps = useMayKeep(e.channelId);
  return (
    <>
      <Toolbar>
        {keeps && (
          <KeeperActions entry={e} save={save} remove={remove} onEdit={onEdit} onClose={onClose} />
        )}
        {e.messageId && (
          <Button
            variant="ghost"
            render={<Link to="/messages/$messageId" params={{ messageId: e.messageId }} />}
          >
            {t('memory.record.open')}
          </Button>
        )}
      </Toolbar>
      <ErrorText error={save.error ?? (e.state === 'proposed' ? remove.error : null)} />
    </>
  );
}

/** What whoever may post in the channel does with an entry; the server
 * refuses everyone else (CanPost), an archived channel's members too. */
function KeeperActions({
  entry: e,
  save,
  remove,
  onEdit,
  onClose,
}: {
  entry: ChannelEntry;
  save: ReturnType<typeof useSaveEntry>;
  remove: ReturnType<typeof useDeleteEntry>;
  onEdit: (mode: EntryMode) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const proposed = !e.inEffect;
  const unconfirmed = e.state === 'proposed';
  return (
    <>
      {unconfirmed && <ConfirmButton entry={e} onEdit={onEdit} />}
      <Button
        variant="secondary"
        onClick={() => {
          onEdit('edit');
        }}
      >
        {t('memory.record.edit')}
      </Button>
      {!proposed && e.kind !== 'decision' && (
        <Button
          variant="secondary"
          loading={save.isPending}
          onClick={() => {
            if (e.closed && e.kind === 'actionItem') onEdit('reopen');
            else save.mutate({ id: e.id, confirm: false, change: { closed: !e.closed } });
          }}
        >
          {t(closeLabel(e))}
        </Button>
      )}
      {unconfirmed && (
        <Button
          variant="danger"
          loading={remove.isPending}
          onClick={() => {
            remove.mutate(e.id, { onSuccess: onClose });
          }}
        >
          {t(proposed ? 'memory.record.reject' : 'memory.record.undo')}
        </Button>
      )}
    </>
  );
}

/** Whether the reader may confirm, change or remove a channel's entries:
 * whoever may post there (voiceIn), not in an archived channel. */
export function useMayKeep(channelId: string): boolean {
  const channel = useChannel(channelId).data;
  const guest = useMe().data?.role === 'guest';
  return (
    !guest &&
    channel !== undefined &&
    channel.role !== undefined &&
    !channel.archived &&
    voiceIn(channel).post
  );
}

/** Removing a confirmed entry, in the danger panel. */
function RemoveEntry({
  entry,
  remove,
  onRemoved,
}: {
  entry: ChannelEntry;
  remove: ReturnType<typeof useDeleteEntry>;
  onRemoved: () => void;
}) {
  const { t } = useTranslation();
  return (
    <DangerPanel
      actions={[
        {
          title: t('memory.record.removeTitle'),
          body: t('memory.record.removeBody'),
          label: t('memory.record.remove'),
          pending: remove.isPending,
          onClick: () => {
            remove.mutate(entry.id, { onSuccess: onRemoved });
          },
        },
      ]}
    >
      <ErrorText error={remove.error} />
    </DangerPanel>
  );
}

/** What closing or reopening a confirmed entry says. */
function closeLabel(e: ChannelEntry): string {
  if (e.closed) return 'memory.record.reopen';
  return e.kind === 'question' ? 'memory.record.markAnswered' : 'memory.record.markDone';
}

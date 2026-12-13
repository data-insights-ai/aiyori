// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Stack, Toolbar } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { DangerPanel, SideDialog } from '../../ui/page/dialogs';
import { zoned } from '../../ui/when';
import { ErrorText } from '../../ui/ErrorText';
import { useTimeZone } from '../people';
import { useNames } from '../people/directory';
import type { EntryMode } from './EntryDialog';
import { type ChannelEntry, useDeleteEntry, useSaveEntry } from './queries';

/** An entry's facts, to read in a line: what kind, who and when for an
 * action item, whether it is closed, and who proposed it. */
export function useEntryFacts(e: ChannelEntry): string[] {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const name = useNames();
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
        when: new Intl.DateTimeFormat(i18n.language, {
          ...zoned(zone),
          dateStyle: 'medium',
        }).format(new Date(e.dueAt)),
      }),
    );
  if (e.closed)
    parts.push(t(e.kind === 'question' ? 'memory.record.answered' : 'memory.record.done'));
  if (e.state === 'proposed' && e.proposedBy)
    parts.push(t('memory.record.proposedBy', { name: name(e.proposedBy) }));
  return parts;
}

/** Confirms a proposal; an action item without an owner or a day is
 * confirmed in the dialog, which asks for them. Its name holds the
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
  return (
    <>
      <Button
        size="sm"
        aria-label={t('memory.record.confirmNamed', { name: e.text })}
        loading={save.isPending}
        onClick={() => {
          if (incomplete) onEdit('confirm');
          else save.mutate({ id: e.id, confirm: true, change: {} });
        }}
      >
        {t('memory.record.confirm')}
      </Button>
      <ErrorText error={save.error} />
    </>
  );
}

/**
 * An entry opened from its row: its facts, and what a person may do with
 * it: confirm, edit or reject a proposal; edit, close or reopen and
 * remove a confirmed entry; go to the message it came from.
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
  const save = useSaveEntry(e.channelId);
  const remove = useDeleteEntry(e.channelId);
  const proposed = e.state === 'proposed';
  return (
    <SideDialog
      eyebrow={t(`memory.kind.${e.kind}`)}
      title={e.text}
      {...(detail ? { lede: detail } : {})}
      onClose={onClose}
    >
      <Stack gap={16}>
        <Toolbar>
          {proposed && <ConfirmButton entry={e} onEdit={onEdit} />}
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
          {e.messageId && (
            <Button
              variant="ghost"
              render={<Link to="/messages/$messageId" params={{ messageId: e.messageId }} />}
            >
              {t('memory.record.open')}
            </Button>
          )}
          {proposed && (
            <Button
              variant="danger"
              loading={remove.isPending}
              onClick={() => {
                remove.mutate(e.id, { onSuccess: onClose });
              }}
            >
              {t('memory.record.reject')}
            </Button>
          )}
        </Toolbar>
        <ErrorText error={save.error ?? (proposed ? remove.error : null)} />
        {!proposed && <RemoveEntry entry={e} remove={remove} onRemoved={onClose} />}
      </Stack>
    </SideDialog>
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

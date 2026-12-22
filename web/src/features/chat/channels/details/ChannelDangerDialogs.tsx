// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../../api/problem';
import { useMe } from '../../../identity';
import { useRemoveMember } from '../members';
import { failedChange, failureText } from '../../../../ui/ErrorText';
import { saysError } from '../../../../ui/failedChanges';
import { useUpdateChannel } from './settingsQueries';
import type { Channel } from '../..';

/** Leaving a channel from its menu, after a confirmation that says what
 * follows; the last owner is refused, which the dialog says. */
export function LeaveChannelDialog({
  channel,
  title,
  onClose,
}: {
  channel: Channel;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const remove = useRemoveMember(channel.id);
  const navigate = useNavigate();
  const conflict = remove.error instanceof ProblemError && remove.error.status === 409;
  if (conflict) saysError(remove.error);
  return (
    <ConfirmDialog
      open
      tone="danger"
      title={t('chat.settings.leaveTitle', { name: title })}
      body={t('chat.settings.leaveBody')}
      confirmLabel={t('chat.settings.leave')}
      cancelLabel={t('chat.message.cancel')}
      busy={remove.isPending}
      {...(remove.error
        ? { error: conflict ? t('chat.settings.lastOwner') : failureText(remove.error, t) }
        : {})}
      onConfirm={() => {
        remove.mutate(me, { onSuccess: () => void navigate({ to: '/channels' }) });
      }}
      onClose={onClose}
    />
  );
}

/** Archiving a channel, or taking it out of the archive, from its menu,
 * after a confirmation. */
export function ArchiveChannelDialog({
  channel,
  title,
  onClose,
}: {
  channel: Channel;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const update = useUpdateChannel(channel.id);
  const archive = channel.archived ? 'unarchive' : 'archive';
  return (
    <ConfirmDialog
      open
      tone={channel.archived ? 'neutral' : 'danger'}
      title={t(`chat.settings.${archive}Title`, { name: title })}
      body={t(`chat.settings.${archive}Body`)}
      confirmLabel={t(`chat.settings.${archive}`)}
      cancelLabel={t('chat.message.cancel')}
      busy={update.isPending}
      {...failedChange(update.error, t)}
      onConfirm={() => {
        update.mutate({ archived: !channel.archived }, { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}

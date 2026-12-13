// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Dialog } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ChannelMembers } from './Members';
import type { Channel } from '../..';

/** A conversation's members beside it, opened from its header. */
export function MembersDialog({
  channel,
  title,
  onClose,
}: {
  channel: Channel;
  title: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog
      open
      onClose={onClose}
      title={t('chat.channel.membersOf', { name: title })}
      closeLabel={t('chat.thread.close')}
      placement="side"
      size="sm"
    >
      <ChannelMembers channel={channel} />
    </Dialog>
  );
}

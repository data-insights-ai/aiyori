// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { usePeople } from '../../people/directory';
import { useMembers } from '..';

/** Says that guests from outside the organization are in the
 * conversation (docs/explanation/guests.md), so nobody writes there what is not for them;
 * nothing without one. */
export function GuestsNotice({ channelId, me }: { channelId: string; me: string }) {
  const { t } = useTranslation();
  const members = useMembers(channelId);
  const people = usePeople();
  const guests = members.data?.filter((m) => m.userId !== me && people(m.userId).guest).length ?? 0;
  if (guests === 0) return null;
  return (
    <Notice variant="line" inset="surface">
      <NoticeTitle>{t('chat.channel.guests', { count: guests })}</NoticeTitle>
    </Notice>
  );
}

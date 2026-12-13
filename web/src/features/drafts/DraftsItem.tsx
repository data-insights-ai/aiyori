// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { PencilLine } from 'lucide-react';
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import type { DraftedChannels } from '../slots';
import { LaterItem, useScheduleSummary } from '../scheduledmessages';

/** The drafts in the sidebar, with their count, and the conversations
 * that hold one. */
export function DraftsItem() {
  const { t } = useTranslation();
  const drafts = useScheduleSummary().data?.drafts ?? 0;
  return (
    <LaterItem
      to="/drafts"
      label={t('schedule.nav.drafts')}
      count={drafts}
      words={t('schedule.nav.drafts', { count: drafts })}
    >
      <PencilLine />
    </LaterItem>
  );
}

/** The conversations the reader keeps a draft in, which the sidebar marks
 * (slot draftedChannels). */
export const draftedChannels: DraftedChannels = function useDraftedChannels() {
  const ids = useScheduleSummary().data?.draftChannelIds;
  return useMemo(() => new Set(ids), [ids]);
};

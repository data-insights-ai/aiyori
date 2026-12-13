// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Clock } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { LaterItem } from './LaterItem';
import { useScheduleSummary } from './queries';

/** The scheduled messages in the sidebar, with their count; failed
 * messages in the alert tone. */
export function ScheduledItem() {
  const { t } = useTranslation();
  const summary = useScheduleSummary().data;
  const waiting = summary?.scheduled ?? 0;
  const failed = summary?.failed ?? 0;
  return (
    <LaterItem
      to="/scheduled"
      label={t('schedule.nav.scheduled')}
      count={failed || waiting}
      alert={failed > 0}
      words={
        failed > 0
          ? t('schedule.nav.failed', { count: failed })
          : t('schedule.nav.waiting', { count: waiting })
      }
    >
      <Clock />
    </LaterItem>
  );
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { AlarmClock } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { LaterItem, useScheduleSummary } from '../scheduledmessages';

/** The reminders in the sidebar, the due ones counted in the alert tone. */
export function RemindersItem() {
  const { t } = useTranslation();
  const due = useScheduleSummary().data?.dueReminders ?? 0;
  return (
    <LaterItem
      to="/reminders"
      label={t('schedule.nav.reminders')}
      count={due}
      alert
      words={t('schedule.nav.due', { count: due })}
    >
      <AlarmClock />
    </LaterItem>
  );
}

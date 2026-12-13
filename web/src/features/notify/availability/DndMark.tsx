// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import { Moon } from 'lucide-react';
import { useTranslation } from 'react-i18next';

/** Says beside a person's name that they do not want to be disturbed. */
export function DndMark({ away }: { away: boolean }) {
  const { t } = useTranslation();
  return away ? (
    <StatusPill tone="neutral" icon={<Moon aria-hidden />}>
      {t('notify.dnd.mark')}
    </StatusPill>
  ) : null;
}

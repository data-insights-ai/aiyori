// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

/** A period in days as words; 0 is for ever. */
export function useDays(): (days: number) => string {
  const { t } = useTranslation();
  return (days) => (days === 0 ? t('compliance.forever') : t('compliance.days', { count: days }));
}

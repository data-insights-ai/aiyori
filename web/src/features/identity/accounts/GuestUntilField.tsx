// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { DateField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { dayFromNow, maxGuestDays } from './guestDays';
import { useTimeZone } from '../../people';

/** The last day of a guest's access, from tomorrow to a year ahead, in
 * the guest invitation and in a guest's terms. */
export function GuestUntilField({
  id,
  day,
  onChange,
}: {
  id: string;
  day: string;
  onChange: (day: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  return (
    <DateField
      id={id}
      label={t('identity.admin.guestUntil')}
      hint={t('identity.admin.guestUntilHint')}
      value={day}
      onChange={onChange}
      locale={regional(i18n.language)}
      weekStartsOn={1}
      min={dayFromNow(1, zone)}
      max={dayFromNow(maxGuestDays, zone)}
      required
    />
  );
}

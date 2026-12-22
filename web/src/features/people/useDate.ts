// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { useTimeZone } from './timeZone';
import { zoned } from '../../ui/when';

/** Formats an instant as a day in the reader's language and time zone:
 * when a key or a guest's access ends. */
export function useDate() {
  const { i18n } = useTranslation();
  const timeZone = useTimeZone();
  const format = new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'medium',
    ...zoned(timeZone),
  });
  return (at: string) => format.format(new Date(at));
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../../../i18n/regional';
import { usePreferenceValues } from '../queries';
import { useTimeZone } from '../..';
import { formatWhen, sameDay, zoned } from '../../../../ui/when';

/** The hour cycle of the person's time format, to spread into the options
 * of toLocaleTimeString and Intl.DateTimeFormat; empty follows the language. */
export function useClock(): Pick<Intl.DateTimeFormatOptions, 'hourCycle'> {
  const { timeFormat } = usePreferenceValues();
  if (timeFormat === 'auto') return {};
  return { hourCycle: timeFormat === 'h12' ? 'h12' : 'h23' };
}

/** Formats an instant as a short day and time in the reader's language,
 * time zone and clock: a saved or pinned message. */
export function useDateTime() {
  const { i18n } = useTranslation();
  const format = new Intl.DateTimeFormat(regional(i18n.language), {
    dateStyle: 'short',
    timeStyle: 'short',
    ...zoned(useTimeZone()),
    ...useClock(),
  });
  return (at: string) => format.format(new Date(at));
}

/** Formats an instant as a list reads it, "Fri, 27 Nov, 09:00", in the
 * reader's language, time zone and clock: a reminder, a scheduled message. */
export function useListTime() {
  const { i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  return (at: string | Date) => formatWhen(at, regional(i18n.language), zone, clock);
}

/** When something happened, short, as a list's row ends with it: the time
 * today, else the date; in the reader's language, time zone and clock. */
export function useShortWhen() {
  const { i18n } = useTranslation();
  const timeZone = useTimeZone();
  const zone = zoned(timeZone);
  const clock = useClock();
  return (iso: string) => {
    const at = new Date(iso);
    return sameDay(at, new Date(), timeZone)
      ? at.toLocaleTimeString(regional(i18n.language), {
          hour: '2-digit',
          minute: '2-digit',
          ...zone,
          ...clock,
        })
      : at.toLocaleDateString(regional(i18n.language), { day: 'numeric', month: 'short', ...zone });
  };
}

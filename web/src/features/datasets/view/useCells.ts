// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { zoned } from '../../../ui/when';
import { useTimeZone } from '../../people';
import { useDateTime } from '../../people/preferences';
import type { DataSetColumn } from '../queries';
import { textOf } from '../shown';

/** Formats a data set's values in the reader's language: its cells are
 * foreign text, so a value that is no number or time stays as it is. */
export function useCells() {
  const { i18n } = useTranslation();
  const locale = regional(i18n.language);
  const number = new Intl.NumberFormat(locale, { maximumFractionDigits: 4 });
  // A date alone names a day, the same one in every time zone.
  const day = new Intl.DateTimeFormat(locale, { dateStyle: 'short', timeZone: 'UTC' });
  const dateTime = useDateTime();
  const dateHere = new Intl.DateTimeFormat(locale, { dateStyle: 'short', ...zoned(useTimeZone()) });
  const written = (instant: (v: string) => string) => (v: string) => {
    if (Number.isNaN(Date.parse(v))) return v;
    return v.includes('T') ? instant(v) : day.format(new Date(v));
  };
  const time = written(dateTime);
  /** The day of a time, for where its hour says nothing more. */
  const date = written((v) => dateHere.format(new Date(v)));
  return {
    date,
    number: (n: number) => number.format(n),
    time,
    cell: (column: DataSetColumn, v: unknown) => {
      if (column.type === 'number' && typeof v === 'number') return number.format(v);
      return column.type === 'time' ? time(textOf(v)) : textOf(v);
    },
  };
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { type Draft, spansOf } from './draft';

/** The notification hours in words, a line per span: "Monday and Tuesday ·
 * 09:00–17:00". */
export function useSpanLines(draft: Draft): string[] {
  const { t, i18n } = useTranslation();
  const list = new Intl.ListFormat(regional(i18n.language));
  return spansOf(draft).map(
    ({ days, start, end }) =>
      `${list.format(days.map((d) => t(`notify.weekday.${d}.long`)))} · ${start}–${end}`,
  );
}

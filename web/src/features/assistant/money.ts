// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';

/** Formats US dollars in the reader's language, to the cent, or finer for
 * amounts below one. */
export function useUsd() {
  const { i18n } = useTranslation();
  const coarse = new Intl.NumberFormat(regional(i18n.language), {
    style: 'currency',
    currency: 'USD',
  });
  const fine = new Intl.NumberFormat(regional(i18n.language), {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 4,
  });
  return (usd: number) => (usd > 0 && usd < 1 ? fine : coarse).format(usd);
}

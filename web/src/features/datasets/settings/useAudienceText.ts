// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useKnownGroups, usePlaceName } from '../../chat';
import { useNames } from '../../people/directory';
import type { DataSetAudience } from '../queries';

/** Who sees a data set, in a sentence that names them: said before a
 * person connects a source whose result those people will read. */
export function useAudienceText() {
  const { t, i18n } = useTranslation();
  const nameOf = useNames();
  const placeName = usePlaceName();
  const groups = useKnownGroups();
  return (d: {
    channelId: string;
    audience?: DataSetAudience;
    readers?: { people: string[]; groups: string[] };
  }) => {
    const place = placeName(d.channelId);
    if (d.audience === 'own') return t('dataSets.sees.own');
    if (d.audience !== 'chosen') return t('dataSets.sees.channel', { place });
    const names = [
      ...(d.readers?.people ?? []).map(nameOf),
      ...(d.readers?.groups ?? []).map(
        (id) => groups?.find((g) => g.id === id)?.displayName ?? t('dataSets.sees.group'),
      ),
    ];
    const list = new Intl.ListFormat(regional(i18n.language), { type: 'conjunction' });
    return t('dataSets.sees.chosen', { names: list.format(names), place });
  };
}

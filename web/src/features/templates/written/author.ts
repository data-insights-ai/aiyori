// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { usePeople } from '../../people/directory';

/** Who wrote a template, as a name alone and as the words "by …": the
 * reader, a person by name, or a deleted account. */
export function useAuthor() {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const person = usePeople();
  return (id: string | undefined): { name: string; by: string } => {
    if (id === undefined)
      return { name: t('templates.applied.deleted'), by: t('templates.written.byDeleted') };
    if (id === me) return { name: t('templates.written.you'), by: t('templates.written.byYou') };
    const name = person(id).displayName;
    return { name, by: t('templates.written.byAuthor', { name }) };
  };
}

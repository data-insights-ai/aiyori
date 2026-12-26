// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { usePeople } from '../../people/directory';

/** Who wrote a template: the reader, a person by name, or a deleted
 * account. */
export function useAuthorName() {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const person = usePeople();
  return (id: string | undefined): string => {
    if (id === undefined) return t('templates.applied.deleted');
    if (id === me) return t('templates.written.you');
    return person(id).displayName;
  };
}

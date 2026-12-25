// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useDate } from '../../people';
import { useNames } from '../../people/directory';
import type { Document } from '../queries';

/** Who edited a document last, and when. */
export function useEdited() {
  const { t } = useTranslation();
  const date = useDate();
  const nameOf = useNames();
  return (d: Document) =>
    d.updatedBy === undefined
      ? t('documents.edited', { date: date(d.updatedAt) })
      : t('documents.editedBy', { date: date(d.updatedAt), name: nameOf(d.updatedBy) });
}

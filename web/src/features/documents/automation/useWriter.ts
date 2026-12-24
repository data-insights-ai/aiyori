// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useNames } from '../../people/directory';
import type { DocumentEdit } from './queries';

/** Who wrote an edit, as a name and as a line that also says for whom it
 * was written and who accepted it. */
export function useWriter() {
  const { t } = useTranslation();
  const nameOf = useNames();
  const writer = (e: DocumentEdit) => (e.by ? nameOf(e.by) : t('documents.edits.someone'));
  const line = (e: DocumentEdit) =>
    [
      writer(e),
      e.for && t('documents.edits.for', { name: nameOf(e.for) }),
      e.acceptedBy && t('documents.edits.acceptedBy', { name: nameOf(e.acceptedBy) }),
    ]
      .filter(Boolean)
      .join(', ');
  return { writer, line };
}

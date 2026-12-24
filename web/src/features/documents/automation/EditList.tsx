// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { useDateTime } from '../../people/preferences';
import { useDocumentEdits } from './queries';
import { UndoEdit } from './UndoEdit';
import { useWriter } from './useWriter';
import './automation.css';

/** Automation's edits in effect that can still be undone, the newest
 * first: also those that only took blocks away, which have no place in
 * the text. */
export function EditList({ documentId, writes }: { documentId: string; writes: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const at = useDateTime();
  const { line } = useWriter();
  const edits = useDocumentEdits(documentId).data?.items.filter((e) => !e.suggested) ?? [];
  if (edits.length === 0) return null;
  return (
    <section aria-labelledby={id}>
      <h3 id={id}>{t('documents.edits.title')}</h3>
      <ul className="edit-list">
        {edits.toReversed().map((e) => (
          <li key={e.id} className="edit-by">
            <span>
              {at(e.createdAt)} <span className="hint">{line(e)}</span>
            </span>
            {writes && <UndoEdit edit={e} documentId={documentId} />}
          </li>
        ))}
      </ul>
    </section>
  );
}

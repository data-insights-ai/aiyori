// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type DocumentEdit, useUndoEdit } from './queries';
import { useWriter } from './useWriter';

/** Puts back what one edit of automation changed; refused, with the way
 * out, once someone changed those blocks. */
export function UndoEdit({
  edit,
  documentId,
  onDone,
}: {
  edit: DocumentEdit;
  documentId: string;
  onDone?: () => void;
}) {
  const { t } = useTranslation();
  const { writer } = useWriter();
  const undo = useUndoEdit(documentId);
  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        aria-label={t('documents.edits.undoNamed', { name: writer(edit) })}
        loading={undo.isPending}
        onClick={() => {
          undo.mutate(edit.id, { onSuccess: () => onDone?.() });
        }}
      >
        {t('documents.edits.undo')}
      </Button>
      <ErrorText error={undo.error} conflict={t('documents.edits.undoConflict')} />
    </>
  );
}

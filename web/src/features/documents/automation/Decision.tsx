// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type DocumentEdit, useDecideEdit } from './queries';

/** Accepts or rejects a suggestion; one whose blocks are gone can only be
 * rejected. */
export function Decision({
  edit,
  documentId,
  onDone,
}: {
  edit: DocumentEdit;
  documentId: string;
  onDone?: () => void;
}) {
  const { t } = useTranslation();
  const decide = useDecideEdit(documentId);
  const button = (accept: boolean) => ({
    size: 'sm' as const,
    disabled: decide.isPending,
    loading: decide.isPending && decide.variables.accept === accept,
    onClick: () => {
      decide.mutate({ id: edit.id, accept }, { onSuccess: () => onDone?.() });
    },
  });
  return (
    <>
      <div className="edit-actions">
        {!edit.changes.some((c) => c.gone) && (
          <Button {...button(true)}>{t('documents.edits.accept')}</Button>
        )}
        <Button variant="secondary" {...button(false)}>
          {t('documents.edits.reject')}
        </Button>
      </div>
      <ErrorText error={decide.error} conflict={t('documents.edits.conflict')} />
    </>
  );
}

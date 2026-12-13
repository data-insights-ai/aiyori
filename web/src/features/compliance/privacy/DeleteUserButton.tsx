// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, ConfirmDialog } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { useDeleteUser } from '..';

/** An admin's way to delete a person's account for good, after a confirmation. */
export function DeleteUserButton({ userId, name }: { userId: string; name: string }) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  const remove = useDeleteUser();
  const close = () => {
    setAsking(false);
  };
  return (
    <>
      <ErrorText error={remove.error} invalid={t('compliance.delete.lastAdmin')} />
      <Button
        variant="danger"
        size="sm"
        // The visible word, and whose account: one button per row.
        aria-label={t('compliance.deleteUser.button', { name })}
        onClick={() => {
          setAsking(true);
        }}
      >
        {t('compliance.deleteUser.short')}
      </Button>
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={t('compliance.deleteUser.title', { name })}
        body={t('compliance.deleteUser.body')}
        confirmLabel={t('compliance.deleteUser.confirm')}
        cancelLabel={t('compliance.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(userId, { onSettled: close });
        }}
        onClose={close}
      />
    </>
  );
}

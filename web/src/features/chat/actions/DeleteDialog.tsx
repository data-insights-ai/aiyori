// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ConfirmDialog } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { failedChange } from '../../../ui/ErrorText';
import { type Message, useDeleteMessage } from '..';

/** Deletes a message after a confirmation, since a delete cannot be undone. */
export function DeleteDialog({ message, onClose }: { message: Message; onClose: () => void }) {
  const { t } = useTranslation();
  const remove = useDeleteMessage(message.channelId);
  return (
    <ConfirmDialog
      open
      tone="danger"
      title={t('chat.message.deleteTitle')}
      body={t('chat.message.deleteBody')}
      confirmLabel={t('chat.message.delete')}
      cancelLabel={t('chat.message.cancel')}
      busy={remove.isPending}
      {...failedChange(remove.error, t)}
      onConfirm={() => {
        remove.mutate(message, { onSuccess: onClose });
      }}
      onClose={onClose}
    />
  );
}

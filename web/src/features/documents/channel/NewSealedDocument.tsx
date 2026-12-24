// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { emptyText, useCreateSealed } from '../encrypted';
import { TitleDialog } from '../TitleDialog';
import { documentLink } from './documentLink';

/** Creates a document in an encrypted conversation, sealed on this device,
 * and opens it. */
export function NewSealedDocument({
  channelId,
  onClose,
  onDone,
}: {
  channelId: string;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useTranslation();
  const create = useCreateSealed(channelId);
  const navigate = useNavigate();
  return (
    <TitleDialog
      title={t('documents.new')}
      lede={t('documents.encrypted.newLede')}
      submitLabel={t('documents.create')}
      pending={create.isPending}
      error={create.error}
      onSubmit={(title) => {
        create.mutate(emptyText(title), {
          onSuccess: (made) => {
            onDone();
            void navigate(documentLink(made));
          },
        });
      }}
      onClose={onClose}
    />
  );
}

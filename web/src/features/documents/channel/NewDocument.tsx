// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNavigate } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { documentLink } from './documentLink';
import { useCreateDocument } from '../queries';
import { TitleDialog } from '../TitleDialog';

/** Creates a document in a conversation and opens it. */
export function NewDocument({
  channelId,
  onClose,
  onDone = onClose,
}: {
  channelId: string;
  onClose: () => void;
  onDone?: () => void;
}) {
  const { t } = useTranslation();
  const create = useCreateDocument(channelId);
  const navigate = useNavigate();
  return (
    <TitleDialog
      title={t('documents.new')}
      lede={t('documents.newLede')}
      submitLabel={t('documents.create')}
      pending={create.isPending}
      error={create.error}
      onSubmit={(title) => {
        create.mutate(title, {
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

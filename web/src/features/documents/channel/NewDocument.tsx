// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useNavigate } from '@tanstack/react-router';
import { lazy, Suspense } from 'react';
import { useTranslation } from 'react-i18next';

import { useSealing } from '../../chat';
import { useCreateDocument } from '../queries';
import { TitleDialog } from '../TitleDialog';
import { documentLink } from './documentLink';

const NewSealedDocument = lazy(() =>
  import('./NewSealedDocument').then((m) => ({ default: m.NewSealedDocument })),
);

interface Props {
  channelId: string;
  onClose: () => void;
  onDone?: () => void;
}

/** Creates a document in a conversation and opens it. */
export function NewDocument({ channelId, onClose, onDone = onClose }: Props) {
  const sealing = useSealing(channelId);
  const props = { channelId, onClose, onDone };
  if (sealing === 'unknown') return null;
  if (sealing === 'plain') return <NewPlainDocument {...props} />;
  return (
    <Suspense fallback={null}>
      <NewSealedDocument {...props} />
    </Suspense>
  );
}

function NewPlainDocument({ channelId, onClose, onDone }: Required<Props>) {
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

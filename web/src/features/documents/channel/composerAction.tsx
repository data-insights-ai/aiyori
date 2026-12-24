// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { FileText } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { PickerTool } from '../../../ui/composerTools';
import type { ComposerAction } from '../../slots';
import { useChannel } from '../../chat';
import { NewDocument } from './NewDocument';
import { useMayCreateDocuments } from './useMayCreateDocuments';

/** "Document" in the composer's "+": a new one of the conversation, never
 * in a thread, whose message it would be a reply of, and only for whom the
 * workspace lets create one. */
export const documentAction: ComposerAction = function useDocumentAction(context) {
  const { t } = useTranslation();
  const may = useMayCreateDocuments(useChannel(context.channelId).data);
  if (!may || context.external || context.threadRootId !== undefined) return {};
  return {
    buttonOrder: 19,
    button: () => (
      <PickerTool
        label={t('documents.action')}
        icon={<FileText aria-hidden />}
        picker={({ onClose, onDone }) => (
          <NewDocument channelId={context.channelId} onClose={onClose} onDone={onDone} />
        )}
      />
    ),
  };
};

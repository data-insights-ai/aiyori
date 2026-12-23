// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import type { ComposerAction } from '../../slots';
import { AttachButton } from './AttachButton';
import { PendingAttachments } from './PendingAttachments';
import { useDraftAttachments } from './useDraftAttachments';
import { useFileDrop } from './useFileDrop';
import '../files.css';

/** Files in the composer: chosen with its paperclip or dropped on it, shown above the text while they upload,
 * sent with the message, and kept for the next one when a command takes
 * the text. A file that cannot go (too large, failed, blocked, not encrypted) holds the
 * message until the person takes it out. */
const attachments = (sealed: boolean): ComposerAction =>
  function useAttachmentsAction(context) {
    const { t } = useTranslation();
    const draft = useDraftAttachments(context.channelId, context.threadRootId, sealed);
    const drop = useFileDrop(draft.add);
    return {
      busy: draft.uploading,
      attachmentIds: draft.ids,
      onSent: draft.clear,
      restore: draft.restore,
      ...(draft.refused && {
        // The message does not go without a file the person chose for it.
        beforeSend: () => {
          draft.hold();
          return 'hold' as const;
        },
      }),
      form: drop.handlers,
      above: <PendingAttachments draft={draft} />,
      hint: drop.over && (
        <p className="composer-drop" aria-hidden>
          {t('attachments.hint')}
        </p>
      ),
      button: () => <AttachButton onFiles={draft.add} />,
      buttonOrder: 10,
    };
  };

export const attachmentsAction = attachments(false);

/** Files in an end-to-end encrypted channel's composer: encrypted before
 * they are uploaded (the sealing slot). */
export const sealedAttachmentsAction = attachments(true);

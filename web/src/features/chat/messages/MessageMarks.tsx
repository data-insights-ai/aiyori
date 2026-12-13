// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Bookmark, Pin } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { usePins } from '../organizing';
import type { Message } from '..';
import './messages.css';

/** Above a message, as Mattermost shows them: that the reader saved it and
 * that it is pinned to its channel, now that both are in its "…" menu. */
export function MessageMarks({ message }: { message: Message }) {
  const { t } = useTranslation();
  const pinned = usePins(message.channelId).data?.some((p) => p.message.id === message.id) ?? false;
  if (!message.saved && !pinned) return null;
  return (
    <p className="msg-context msg-marks">
      {pinned && (
        <span className="msg-mark">
          <Pin aria-hidden />
          {t('chat.message.pinnedMark')}
        </span>
      )}
      {message.saved && (
        <span className="msg-mark">
          <Bookmark aria-hidden />
          {t('chat.message.savedMark')}
        </span>
      )}
    </p>
  );
}

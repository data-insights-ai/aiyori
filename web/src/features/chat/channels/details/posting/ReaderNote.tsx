// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Channel } from '../../..';

/** In place of the composer for a reader of an announcement channel: only
 * its posters write there; in the channel it says whether readers reply
 * in threads, in a thread that they do not. */
export function ReaderNote({ channel, thread = false }: { channel: Channel; thread?: boolean }) {
  const { t } = useTranslation();
  const text = thread
    ? t('chat.posting.noteThread')
    : t(channel.readerReplies ? 'chat.posting.noteReplies' : 'chat.posting.note');
  return (
    <div className="chat-join">
      <Notice variant="line">
        <NoticeTitle>{text}</NoticeTitle>
      </Notice>
    </div>
  );
}

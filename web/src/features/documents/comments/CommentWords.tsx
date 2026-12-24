// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import type { Message } from '../../chat';
import { useNamedMentions } from '../../chat/markdown';
import { useDocumentOf } from '../channel';
import { useDocumentComments } from './queries';
import './comments.css';

/** The words of a document a reply is a comment on, under it, and the way
 * to them; or that they were deleted. */
export function CommentWords({ message }: { message: Message }) {
  const { t } = useTranslation();
  const named = useNamedMentions();
  const reply = message.threadRootId !== undefined && message.ciphertext === undefined;
  const document = useDocumentOf(message.channelId, reply ? message.threadRootId : undefined);
  const comments = useDocumentComments(document).data?.items;
  const comment = comments?.find((c) => c.messageId === message.id);
  if (!document || !comment || message.deleted) return null;
  if (comment.quote === undefined)
    return <p className="hint">{t('documents.comments.wordsGone')}</p>;
  const words = named(comment.quote);
  return (
    <Link
      className="comment-words"
      to="/channels/$channelId/documents/$documentId"
      params={{ channelId: document.channelId, documentId: document.id }}
      search={{ beside: 'comments', comment: message.id }}
      aria-label={t('documents.comments.show', { words })}
    >
      {words}
    </Link>
  );
}

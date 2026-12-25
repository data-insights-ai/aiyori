// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { useNamedMentions } from '../../chat/markdown';
import type { DocumentCommentList } from './queries';
import './comments.css';

/** A comment's words with the way to them, or that they were deleted. */
export function Words({
  comment,
  document,
}: {
  comment: DocumentCommentList['items'][number] | undefined;
  document: { id: string; channelId: string };
}) {
  const { t } = useTranslation();
  const named = useNamedMentions();
  if (!comment) return null;
  if (comment.quote === undefined)
    return <p className="hint">{t('documents.comments.wordsGone')}</p>;
  const words = named(comment.quote);
  return (
    <Link
      className="comment-words"
      to="/channels/$channelId/documents/$documentId"
      params={{ channelId: document.channelId, documentId: document.id }}
      search={{ beside: 'comments', comment: comment.messageId }}
      aria-label={t('documents.comments.show', { words })}
    >
      {words}
    </Link>
  );
}

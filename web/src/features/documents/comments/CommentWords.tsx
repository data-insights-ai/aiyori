// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { lazy, Suspense } from 'react';

import { type Message, useSealing } from '../../chat';
import { useDocumentOf } from '../channel';
import { type Document, isSealed } from '../queries';
import { useDocumentComments } from './queries';
import { Words } from './Words';

const SealedCommentWords = lazy(() =>
  import('./SealedCommentWords').then((m) => ({ default: m.SealedCommentWords })),
);

/** The words of a document a reply is a comment on, under it, and the way
 * to them; or that they were deleted. */
export function CommentWords({ message }: { message: Message }) {
  const document = useDocumentOf(message.channelId, message.threadRootId);
  const sealing = useSealing(message.channelId);
  if (!document || message.deleted || sealing === 'unknown') return null;
  // In an encrypted conversation nothing the server says of its words shows.
  const sealed = message.ciphertext !== undefined && isSealed(document);
  if (sealed !== (sealing === 'sealed')) return null;
  if (!sealed) return <PlainWords message={message} document={document} />;
  return (
    <Suspense fallback={null}>
      <SealedCommentWords message={message} document={document} />
    </Suspense>
  );
}

function PlainWords({ message, document }: { message: Message; document: Document }) {
  const comments = useDocumentComments(document).data?.items;
  return <Words comment={comments?.find((c) => c.messageId === message.id)} document={document} />;
}

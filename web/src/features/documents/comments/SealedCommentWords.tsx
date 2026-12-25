// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Message } from '../../chat';
import { useOpenDocument } from '../encrypted';
import type { Document } from '../queries';
import { useSealedComments } from './sealed';
import { Words } from './Words';

/** The words a sealed reply is a comment on. */
export function SealedCommentWords({
  message,
  document,
}: {
  message: Message;
  document: Document;
}) {
  const comments = useSealedComments(useOpenDocument(document))?.items;
  return <Words comment={comments?.find((c) => c.messageId === message.id)} document={document} />;
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

import { useDocuments } from '../queries';

/** The document a message stands for, if one does; undefined asks for
 * none. All messages of a conversation share its list of documents; an
 * older page of it is read only for a message older than those listed,
 * whose ids, like the messages', grow with time. */
export function useDocumentOf(channelId: string, messageId: string | undefined) {
  const own = messageId !== undefined;
  const { data, hasNextPage, isFetching, fetchNextPage } = useDocuments(channelId, own);
  const all = data?.pages.flatMap((p) => p.items) ?? [];
  const oldest = all.at(-1)?.messageId;
  const older = own && hasNextPage && !isFetching && oldest !== undefined && messageId < oldest;
  useEffect(() => {
    if (older) void fetchNextPage();
  }, [older, fetchNextPage]);
  return own ? all.find((d) => d.messageId === messageId) : undefined;
}

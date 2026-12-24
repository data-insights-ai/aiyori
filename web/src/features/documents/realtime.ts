// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { documentKeys } from './queries';

/** What a conversation's topic makes stale: the list of documents and which is
 * the channel's, not for an edit of the text, which the open editors fetch; the comments of one,
 * also when a reply is deleted; the versions kept. Undefined for other
 * events. */
export function documentEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (!event.channelId) return undefined;
  if (event.type === 'channel.stale')
    return [
      documentKeys.list(event.channelId),
      documentKeys.ofChannel(event.channelId),
      documentKeys.comments(event.channelId),
    ];
  if (event.type === 'message.deleted' && event.threadRootId !== undefined)
    return [documentKeys.comments(event.channelId)];
  // The server does not know which sealed replies are comments.
  if (event.type === 'message.posted' && event.threadRootId !== undefined)
    return [documentKeys.sealedComments(event.channelId)];
  if (event.type !== 'document.changed') return undefined;
  const id = event.documentId ?? '';
  switch (event.change) {
    // What a sealed one's open page hears itself.
    case 'text':
    case 'objections':
    case 'due':
      return [];
    case 'comments':
      return [documentKeys.commentsOn({ id, channelId: event.channelId })];
    case 'version':
      // The words of the comments may read differently by now.
      return [
        documentKeys.versions(id),
        documentKeys.commentsOn({ id, channelId: event.channelId }),
      ];
    default:
      return [documentKeys.list(event.channelId), documentKeys.ofChannel(event.channelId)];
  }
}

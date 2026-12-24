// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { chatKeys } from '../chat';
import { documentKeys } from './queries';

/** What a conversation's topic makes stale: the list of documents and which is
 * the channel's, not for an edit of the text, which the open editors fetch;
 * the comments of one, also when a reply is deleted; the versions kept; what
 * automation suggests and wrote; a search once a document comes, goes or is
 * renamed. Undefined for other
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
  if (event.type !== 'document.changed') return undefined;
  const id = event.documentId ?? '';
  switch (event.change) {
    case 'text':
      return [];
    case 'comments':
      return [documentKeys.commentsOn({ id, channelId: event.channelId })];
    case 'edits':
      return [documentKeys.edits(id)];
    case 'version':
      // The words of the comments, and what automation wrote, may read
      // differently by now.
      return [
        documentKeys.edits(id),
        documentKeys.versions(id),
        documentKeys.commentsOn({ id, channelId: event.channelId }),
      ];
    default:
      return [
        documentKeys.list(event.channelId),
        documentKeys.ofChannel(event.channelId),
        chatKeys.search,
      ];
  }
}

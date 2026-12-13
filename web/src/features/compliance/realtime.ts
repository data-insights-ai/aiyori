// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { chatKeys } from '../chat';
import { notifyKeys } from '../notify';
import { complianceKeys } from './queries';

/** Retention: a changed policy refetches the periods shown; threads it
 * removed, or history an import added, refetch what shows the channel,
 * whose ids nobody knows. Undefined for other events. */
export function retentionKeys(event: RealtimeEvent): QueryKey[] | undefined {
  const channel = event.channelId;
  switch (event.type) {
    case 'retention.updated':
      return [complianceKeys.all];
    case 'channel.retention_updated':
    // Left: its retention is no longer heard of.
    case 'channel.stale':
      return channel ? [complianceKeys.channel(channel)] : [];
    case 'messages.expired':
    case 'messages.imported':
      return channel
        ? [
            chatKeys.messages(channel),
            chatKeys.pins(channel),
            chatKeys.mine,
            chatKeys.saved,
            chatKeys.threads,
            ['chat', 'replies'],
            ['chat', 'message'],
            notifyKeys.inbox,
            chatKeys.search,
          ]
        : [];
    default:
      return undefined;
  }
}

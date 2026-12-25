// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { chatKeys } from '../chat';
import { memoryKeys } from './queries';

/** A channel's record and a search that found of it, on the channel's
 * topic; the person's notes for an assistant, on their own; all of it once
 * events were missed. Undefined for other events. */
export function memoryEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type === 'resync') return [memoryKeys.all];
  // Changed, or left: its entries are no longer heard of.
  if (
    (event.type === 'channel-entries.changed' || event.type === 'channel.stale') &&
    event.channelId
  )
    return event.type === 'channel.stale'
      ? [memoryKeys.entries(event.channelId)]
      : [memoryKeys.entries(event.channelId), chatKeys.search];
  if (event.type === 'agent-notes.changed')
    return [event.agentId ? memoryKeys.notes(event.agentId) : memoryKeys.allNotes];
  return undefined;
}

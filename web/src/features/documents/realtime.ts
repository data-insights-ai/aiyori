// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { documentKeys } from './queries';

/** A conversation's list of documents, on its topic, for what the list
 * shows: not for an edit of the text, which the open editors fetch.
 * Undefined for other events. */
export function documentEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (!event.channelId) return undefined;
  if (event.type === 'channel.stale') return [documentKeys.list(event.channelId)];
  if (event.type !== 'document.changed') return undefined;
  return event.change === 'text' ? [] : [documentKeys.list(event.channelId)];
}

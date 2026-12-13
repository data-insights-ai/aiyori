// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { shareKey } from './shareQueries';

/** A channel's share with another workspace. Undefined for other events. */
export const shareEventKeys = (event: RealtimeEvent): QueryKey[] | undefined =>
  // Changed, or left: its share is no longer heard of.
  event.type === 'share.changed' || event.type === 'channel.stale'
    ? event.channelId
      ? [shareKey(event.channelId)]
      : []
    : undefined;

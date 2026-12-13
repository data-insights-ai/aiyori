// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { meetingKeys } from './meetingQueries';

/** A channel's meeting feeds, one feed's imports, or the tools set up.
 * Undefined for other events. */
export function meetingEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'meeting_feeds.changed':
    // Left: its feeds are no longer heard of.
    case 'channel.stale':
      return event.channelId ? [meetingKeys.feeds(event.channelId)] : [];
    case 'meeting_import.updated':
      return event.feedId ? [meetingKeys.imports(event.feedId)] : [];
    case 'meeting_apps.changed':
      return [meetingKeys.apps];
    default:
      return undefined;
  }
}

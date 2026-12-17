// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { invocationKeys } from './queries';

/** The events of agents asked where they are no member: a conversation's
 * rules (its tab and banner), the workspace's switch, which every
 * conversation's rules carry, and all of them after a resync. Undefined
 * for other events. */
export function invocationEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'agent_access.changed':
    // Left: its rules are no longer heard of.
    case 'channel.stale':
      return event.channelId ? [invocationKeys.access(event.channelId)] : [];
    case 'agent_settings.changed':
      return [invocationKeys.settings, invocationKeys.allAccess];
    case 'resync':
      return [invocationKeys.all];
    default:
      return undefined;
  }
}

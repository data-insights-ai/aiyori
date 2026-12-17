// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { holdingKey } from '../../realtime/holding';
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
    // An account added, a role (an admin sees everyone's agents) or an
    // assistant changed: the list of every agent.
    case 'account.created':
    case 'role.changed':
    case 'assistants.changed':
      return [invocationKeys.agents];
    // A renamed agent or another runtime: the list only while it shows it.
    case 'profile.updated':
    case 'agent_runtime.changed':
      return event.userId ? [holdingKey(invocationKeys.agents, event.userId)] : [];
    case 'resync':
      return [invocationKeys.all];
    default:
      return undefined;
  }
}

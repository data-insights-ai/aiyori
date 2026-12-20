// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { chatKeys } from '../chat';
import { notifyKeys } from './queries';
import { waitingKeys } from './waiting';

/** Notifications, the inbox and one's settings. Undefined for other
 * events. Others' do not disturb comes with their presence (chat/presence). */
export function notifyEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'notification.created':
    case 'notification.changed':
    case 'notifications.read':
      return [notifyKeys.list, notifyKeys.inbox];
    case 'message.alerted':
      // A direct message or a thread reply, which keeps no notification:
      // the inbox, and the bell that counts it, list its conversation or
      // thread.
      return [notifyKeys.inbox];
    case 'proposals.changed':
      // Something waits for the person now, or no longer: an agent's or a
      // workflow's proposal, on their user topic or a channel's.
      return [waitingKeys.all];
    case 'notification-settings.changed':
      // A conversation's ignoreBroadcasts changes the list's counts.
      return [notifyKeys.settings, notifyKeys.inbox, chatKeys.mine];
    default:
      return undefined;
  }
}

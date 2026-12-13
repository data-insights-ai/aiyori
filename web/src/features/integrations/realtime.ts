// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryKey } from '@tanstack/react-query';

import type { RealtimeEvent } from '../../realtime/contract';
import { integrationKeys } from './queries';

/** The integrations' events: a channel's webhooks, a service account's
 * webhook, one webhook's
 * deliveries and every channel's commands, and all of them after a
 * resync. Undefined for other events. */
export function integrationEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  switch (event.type) {
    case 'webhooks.changed':
    // Left: its webhooks are no longer heard of.
    case 'channel.stale':
      return event.channelId ? [integrationKeys.webhooks(event.channelId)] : [];
    case 'delivery.updated':
      return event.webhookId ? [integrationKeys.deliveries(event.webhookId)] : [];
    case 'account_webhook.changed':
      return event.accountId ? [integrationKeys.accountWebhook(event.accountId)] : [];
    case 'commands.changed':
      return [integrationKeys.allCommands, integrationKeys.slashCommands];
    // A connection that came back without what it missed: everything
    // under the integrations' keys (GIFs, dictation, meetings, shares,
    // Google's reads among them) refetches.
    case 'resync':
      return [integrationKeys.all];
    default:
      return undefined;
  }
}

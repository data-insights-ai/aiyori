// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Integrations in the app: their section of the administration, a
// conversation's integrations tab, the header's link to its webhooks, the
// composer's slash commands, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import { manages } from '../chat/channels';
import type { FeatureManifest } from '../slots';
import { integrable } from './integrable';
import { integrationEventKeys } from './realtime';

const adminPage = () => import('./admin/IntegrationsAdminPage');

const commandsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'commands',
  component: lazyRouteComponent(adminPage, 'SlashCommandsAdminPage'),
});

export const integrations = {
  admin: [{ group: 'records', label: 'integrations.command.title', route: commandsRoute }],
  // For the conversation's owners and admins: its meeting feeds and webhooks.
  channelTabs: [
    {
      id: 'integrations',
      label: 'chat.details.integrations',
      shown: (channel, admin) => manages(channel, admin) && integrable(channel),
      Tab: lazyRouteComponent(
        () => import('./channel/ChannelIntegrationsTab'),
        'ChannelIntegrationsTab',
      ),
    },
  ],
  // A service account's webhook, in its dialog.
  serviceAccountParts: [
    lazyRouteComponent(() => import('./accountwebhook'), 'AccountWebhookSection'),
  ],
  realtime: { keys: integrationEventKeys },
  composerActions: [() => import('./commands/composerAction').then((m) => m.commandsAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

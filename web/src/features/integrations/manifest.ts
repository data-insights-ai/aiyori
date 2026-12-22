// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Integrations in the app: an outside agent's webhook in its dialog, the
// composer's slash commands, and their events. Webhooks and commands of
// their own are workflows since 0.5.0 (ADR 0037): the channel's Workflows
// tab and the admins' overview list them.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { integrationEventKeys } from './realtime';

export const integrations = {
  // A service account's webhook, in its dialog.
  externalAgentParts: [
    lazyRouteComponent(() => import('./accountwebhook'), 'AccountWebhookSection'),
  ],
  realtime: { keys: integrationEventKeys },
  composerActions: [() => import('./commands').then((m) => m.commandsAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

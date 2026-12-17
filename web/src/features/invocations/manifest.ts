// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Agents asked where they are no member (the invocations module, ADR 0040):
// a conversation's Agents tab and the banner above its messages, the
// agents its mention list offers, the notice of an outside agent's host
// in the composer, a service account's opt-in and log in its dialog,
// Administration → Agents, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { mentionAgents } from './access/mentionable';
import { invocationEventKeys } from './realtime';

const access = () => import('./access');

const agentsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'agents',
  component: lazyRouteComponent(() => import('./admin'), 'AgentsAdminPage'),
});

export const invocations = {
  admin: [{ group: 'organization', label: 'invocations.admin.title', route: agentsRoute }],
  channelTabs: [
    {
      id: 'agents',
      label: 'invocations.tab',
      // Every conversation that is not end-to-end encrypted, direct and
      // group ones too, where their people give, see and withdraw their
      // yes (ADR 0040, "Where it shows"); the AI tab shows only where
      // integrations may act.
      shown: (channel) => !channel.encrypted,
      Tab: lazyRouteComponent(access, 'AgentsTab'),
    },
  ],
  channelNotices: [lazyRouteComponent(access, 'AgentsBanner')],
  mentionAgents: [mentionAgents],
  serviceAccountParts: [lazyRouteComponent(() => import('./envelope'), 'AgentEnvelopeSection')],
  composerActions: [() => import('./notice').then((m) => m.agentNoticeAction)],
  realtime: { keys: invocationEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

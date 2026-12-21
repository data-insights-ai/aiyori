// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Agents (the invocations module, ADR 0040): Settings → Agents and
// Administration → Agents, which list every agent (listAgents) and open
// each in its kind's dialog (slot agentKinds), and the addresses they
// replaced; Administration → Limits; a conversation's Agents tab and the banner above its
// messages, the agents its mention list offers, the notice of an outside
// agent's host in the composer, the "read: …" line of a reply without
// membership, a service account's opt-in and log in its dialog, and
// their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, movedRoute, settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { mentionAgents } from './access/mentionable';
import { invocationEventKeys } from './realtime';

const access = () => import('./access');

const agentsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'agents',
  component: lazyRouteComponent(() => import('./admin'), 'AgentsAdminPage'),
});

// Every limit on what agents use, in one place (docs/explanation/agents.md, "Cost").
const limitsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'limits',
  component: lazyRouteComponent(() => import('./limits'), 'LimitsPage'),
});

const mySettingsRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'agents',
  component: lazyRouteComponent(() => import('./settings'), 'AgentsSettingsPage'),
});

export const invocations = {
  routes: [
    movedRoute('/settings/ai/assistants', '/settings/agents'),
    movedRoute('/settings/service-accounts', '/settings/agents'),
    movedRoute('/admin/ai/assistants', '/admin/agents'),
    movedRoute('/admin/service-accounts', '/admin/agents'),
  ],
  settings: [
    {
      group: 'account',
      label: 'sections.agents',
      after: 'sections.settings.notifications',
      route: mySettingsRoute,
    },
  ],
  admin: [
    {
      group: 'organization',
      label: 'sections.agents',
      after: 'sections.admin.people',
      route: agentsRoute,
    },
    {
      group: 'organization',
      label: 'sections.limits',
      after: 'sections.agents',
      route: limitsRoute,
    },
  ],
  channelTabs: [
    {
      id: 'agents',
      label: 'invocations.tab',
      // Every conversation that is not end-to-end encrypted, direct and
      // group ones too, where their people give, see and withdraw their
      // yes (docs/explanation/agents.md, "Where it shows"); the assistants' settings in it
      // show only where integrations may act (agentsTabParts).
      shown: (channel) => !channel.encrypted,
      // It replaced the AI tab.
      formerly: ['ai'],
      Tab: lazyRouteComponent(access, 'AgentsTab'),
    },
  ],
  channelNotices: [lazyRouteComponent(access, 'AgentsBanner')],
  // The "read: …" line of a reply without membership, first under its text.
  messageParts: [
    {
      place: 'lead',
      Part: lazyRouteComponent(() => import('./reply'), 'ReadGrantLine'),
    },
  ],
  mentionAgents: [mentionAgents],
  externalAgentParts: [lazyRouteComponent(() => import('./envelope'), 'AgentEnvelopeSection')],
  agentOptIn: [lazyRouteComponent(() => import('./envelope'), 'OptIn')],
  composerActions: [() => import('./notice').then((m) => m.agentNoticeAction)],
  realtime: { keys: invocationEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

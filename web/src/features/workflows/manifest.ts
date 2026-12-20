// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Workflows (docs/adr/0037-workflows.md): a channel's Workflows tab with
// its workflows, their runs and the channel's own limits; Settings →
// Workflows with the caller's own; the admins'
// overview of every workflow with the workspace's policy; the catalog of
// kinds and the events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { workflowEventKeys } from './realtime';

const overviewRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'workflows',
  component: lazyRouteComponent(() => import('./overview'), 'WorkflowsOverview'),
});

// Settings → Workflows: the caller's own (scope person).
const ownRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'workflows',
  component: lazyRouteComponent(() => import('./own'), 'OwnWorkflows'),
});

export const workflows = {
  // A guest owns no workflow.
  settings: [{ group: 'account', label: 'workflows.own.title', route: ownRoute }],
  admin: [{ group: 'organization', label: 'workflows.overview.title', route: overviewRoute }],
  channelTabs: [
    {
      id: 'workflows',
      label: 'workflows.tab',
      // A direct conversation has no workflows, and an end-to-end
      // encrypted one none the server could run (ADR 0037).
      shown: (channel) => channel.kind !== 'direct' && !channel.encrypted,
      Tab: lazyRouteComponent(() => import('./channel'), 'ChannelWorkflows'),
    },
  ],
  realtime: { keys: workflowEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

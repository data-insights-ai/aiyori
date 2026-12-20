// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Workflows (docs/adr/0037-workflows.md): a channel's Workflows tab with
// its workflows, their runs and the channel's own limits; the admins'
// overview of every workflow with the workspace's policy; the catalog of
// kinds and the events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { workflowEventKeys } from './realtime';

const overviewRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'workflows',
  component: lazyRouteComponent(() => import('./overview'), 'WorkflowsOverview'),
});

export const workflows = {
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
  // A question of a workflow that waits for the person, in Waiting for you.
  proposals: [{ kind: 'ask', Part: lazyRouteComponent(() => import('./AskItem'), 'AskItem') }],
  realtime: { keys: workflowEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

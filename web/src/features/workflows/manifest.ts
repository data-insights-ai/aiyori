// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Workflows (docs/adr/0037-workflows.md): a channel's Workflows tab with
// its workflows, their runs and the channel's own limits; Settings →
// Workflows with the caller's own; the admins' overview of every
// workflow with the workspace's policy; the builder of one workflow;
// the runs on the Limits page; a channel's upkeep and its digest in
// documents; the catalog of kinds and the events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { builderSearch, newWorkflowSearch } from './builderLink';
import { workflowEventKeys } from './realtime';
import { isRecentParams } from './upkeep/recentParams';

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

// The builder, a page of its own (docs/explanation/workflows.md, "Authoring").
const newWorkflowRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/workflows/new',
  validateSearch: newWorkflowSearch,
  component: lazyRouteComponent(() => import('./builder'), 'NewWorkflowPage'),
});

const builderRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/workflows/$workflowId',
  validateSearch: builderSearch,
  component: lazyRouteComponent(() => import('./builder'), 'WorkflowBuilderPage'),
});

export const workflows = {
  routes: [newWorkflowRoute, builderRoute],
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
  // Above an answer an event rule started: the rule is a workflow now.
  messageParts: [
    {
      place: 'answer',
      Part: lazyRouteComponent(() => import('./RuleMark'), 'AnswerRuleMark'),
    },
  ],
  // The workflows' runs on the Limits page.
  limits: [lazyRouteComponent(() => import('./policy'), 'RunLimits')],
  // What of a workflow waits for the person, in Waiting for you: its
  // question, and its calls that wait to be confirmed, and a
  // copy of their own that waits for them to check it.
  proposals: [
    { kind: 'ask', Part: lazyRouteComponent(() => import('./AskItem'), 'AskItem') },
    {
      kind: 'callConfirm',
      Part: lazyRouteComponent(() => import('./endpoints'), 'CallConfirmItem'),
    },
    {
      kind: 'workflowReview',
      Part: lazyRouteComponent(() => import('./own'), 'ReviewItem'),
    },
  ],
  // What a channel's upkeep wrote last, in a document.
  liveBlocks: [
    {
      kind: 'recent',
      label: 'workflows.recent.name',
      accepts: isRecentParams,
      Block: lazyRouteComponent(() => import('./upkeep'), 'RecentBlock'),
      Settings: lazyRouteComponent(() => import('./upkeep'), 'RecentSettings'),
    },
  ],
  realtime: { keys: workflowEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Workflows (docs/adr/0037-workflows.md): a channel's workflows, their
// catalog of kinds and their event, and the channel's own limits in its
// settings. The list editor follows on these queries.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { workflowEventKeys } from './realtime';

export const workflows = {
  channelSettings: [lazyRouteComponent(() => import('./limits'), 'WorkflowLimits')],
  realtime: { keys: workflowEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Data sets in the app: a conversation's list of them in its details, the
// workspace's policy, and a workflow's first write in Waiting for you.
// None in an end-to-end encrypted conversation.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { dataSetEventKeys } from './realtime';

const policyRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'data-sets',
  component: lazyRouteComponent(() => import('./policy/DataSetPolicy'), 'DataSetPolicy'),
});

export const datasets = {
  admin: [{ group: 'organization', label: 'dataSets.plural', route: policyRoute }],
  channelTabs: [
    {
      id: 'data-sets',
      label: 'dataSets.plural',
      shown: (channel) => !channel.encrypted,
      Tab: lazyRouteComponent(() => import('./channel/ChannelDataSets'), 'ChannelDataSetsTab'),
    },
  ],
  proposals: [
    {
      kind: 'dataSetWrite',
      Part: lazyRouteComponent(() => import('./proposals/WriteItem'), 'WriteItem'),
    },
  ],
  realtime: { keys: dataSetEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

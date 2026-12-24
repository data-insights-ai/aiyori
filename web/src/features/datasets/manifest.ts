// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Data sets in the app: a conversation's list of them in its details, the
// workspace's policy, a workflow's first write in Waiting for you, and the
// live block `data` of documents.
// None in an end-to-end encrypted conversation.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { isDataParams } from './live/params';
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
  liveBlocks: [
    {
      kind: 'data',
      label: 'dataSets.one',
      accepts: isDataParams,
      Block: lazyRouteComponent(() => import('./live/DataBlock'), 'DataBlock'),
      Settings: lazyRouteComponent(() => import('./live/DataBlockSettings'), 'DataBlockSettings'),
    },
  ],
  realtime: { keys: dataSetEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

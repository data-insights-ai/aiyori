// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Search in the app: the results page.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { isQueryParams } from './queryParams';
import { searchEventKeys } from './realtime';
import { searchParams } from './searchParams';

const searchRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/search',
  validateSearch: searchParams,
  component: lazyRouteComponent(() => import('./SearchPage'), 'SearchRoute'),
});

export const search = {
  routes: [searchRoute],
  // The messages that answer a question, in a document.
  liveBlocks: [
    {
      kind: 'query',
      label: 'search.live.name',
      accepts: isQueryParams,
      most: 10,
      Block: lazyRouteComponent(() => import('./QueryBlock'), 'QueryBlock'),
      Settings: lazyRouteComponent(() => import('./QueryBlock'), 'QuerySettings'),
    },
  ],
  realtime: { keys: searchEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

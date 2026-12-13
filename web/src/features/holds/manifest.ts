// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Legal holds in the app (the holds module): their section of the
// administration, which only compliance accounts see, and their event.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { holdsRealtimeKeys } from './realtime';

const holdsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'legal-holds',
  component: lazyRouteComponent(() => import('./HoldsPage'), 'HoldsPage'),
});

export const holds = {
  admin: [{ group: 'records', label: 'holds.title', route: holdsRoute, compliance: true }],
  realtime: { keys: holdsRealtimeKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Imports in the app: their section of the administration and their event.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { importKeys } from './importQueries';

const importsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'imports',
  component: lazyRouteComponent(() => import('./ImportsPanel'), 'ImportsPanel'),
});

export const imports = {
  admin: [{ group: 'organization', label: 'imports.title', route: importsRoute }],
  // An import changed, on each admin's own topic.
  realtime: { keys: (event) => (event.type === 'import.updated' ? [importKeys.all] : undefined) },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

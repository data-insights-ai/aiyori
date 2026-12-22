// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Provisioning (SCIM) in the app: its section of the administration, where
// an admin connects a sign-on provider's provisioning (docs/explanation/provisioning.md).
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { scimKeys } from './queries';

const provisioningRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'provisioning',
  component: lazyRouteComponent(() => import('./ScimAdmin'), 'ScimAdminPage'),
});

export const scim = {
  admin: [{ group: 'organization', label: 'scim.title', route: provisioningRoute }],
  // A provider's provisioning was connected, changed or removed.
  realtime: {
    keys: (event) => (event.type === 'sign_on.changed' ? [scimKeys.connections] : undefined),
  },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

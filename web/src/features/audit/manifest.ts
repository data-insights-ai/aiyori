// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The audit log in the app: its section of the administration.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { auditKeys } from './queries';

const auditRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'audit',
  component: lazyRouteComponent(() => import('./AuditPage'), 'AuditPage'),
});

export const audit = {
  admin: [{ group: 'records', label: 'sections.admin.audit', route: auditRoute }],
  // An entry was recorded; it goes to the admins, who read the log.
  realtime: {
    keys: (event) => (event.type === 'audit.recorded' ? [auditKeys.events] : undefined),
  },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Malware scanning of uploads: its section of the administration and its
// event. What a file's scan says shows with the file (features/files).
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { scanningEventKeys } from './realtime';

const scanningRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'scanning',
  component: lazyRouteComponent(() => import('./ScanningSettingsPanel'), 'ScanningSettings'),
});

export const scanning = {
  admin: [{ group: 'records', label: 'scanning.admin.title', route: scanningRoute }],
  realtime: { keys: scanningEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

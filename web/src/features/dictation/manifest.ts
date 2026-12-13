// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Dictation: the microphone in the composer, its section of the
// administration, and its event. Never in an end-to-end encrypted channel:
// it is no sealed composer action, as the words would leave the browser.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { dictationEventKeys } from './realtime';

const dictationRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'dictation',
  component: lazyRouteComponent(() => import('./DictationSettingsPanel'), 'DictationSettings'),
});

export const dictation = {
  admin: [{ group: 'records', label: 'dictation.admin.title', route: dictationRoute }],
  realtime: { keys: dictationEventKeys },
  composerActions: [() => import('./composerAction').then((m) => m.dictationAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

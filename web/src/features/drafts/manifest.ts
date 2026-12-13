// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Drafts in the app: their page, their sidebar entry and mark, the composer's text
// kept as a draft, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { draftedChannels, DraftsItem } from './DraftsItem';
import { draftEventKeys } from './realtime';

const draftsRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/drafts',
  component: lazyRouteComponent(() => import('./DraftsPage'), 'DraftsPage'),
});

export const drafts = {
  routes: [draftsRoute],
  sidebar: [DraftsItem],
  draftedChannels: [draftedChannels],
  realtime: { keys: draftEventKeys },
  composerActions: [() => import('./composerAction').then((m) => m.draftAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

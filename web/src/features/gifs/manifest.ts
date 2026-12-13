// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// GIFs in the app: their section of the administration, `/gif` in the
// composer, a posted GIF in a message, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { isPostedGif } from './gifLink';
import { gifEventKeys } from './realtime';

const gifsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'gifs',
  component: lazyRouteComponent(() => import('./GifSettingsPanel'), 'GifSettings'),
});

export const gifs = {
  admin: [{ group: 'records', label: 'gifs.settings.title', route: gifsRoute }],
  markdownImages: [
    { accepts: isPostedGif, Image: lazyRouteComponent(() => import('./GifImage'), 'GifImage') },
  ],
  realtime: { keys: gifEventKeys },
  composerActions: [() => import('./composerAction').then((m) => m.gifAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

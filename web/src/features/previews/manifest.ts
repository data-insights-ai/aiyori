// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Link previews in the app: the previews under a message, which its author
// can remove.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';

export const previews = {
  messageParts: [
    {
      place: 'end',
      Part: lazyRouteComponent(() => import('./LinkPreviews'), 'LinkPreviews'),
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

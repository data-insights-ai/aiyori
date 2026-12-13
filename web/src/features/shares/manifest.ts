// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Shares in the app: the header's mark of a channel shared with another
// workspace, sharing one in its settings, and their events.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { shareEventKeys } from './realtime';

export const shares = {
  channelHeader: [
    {
      place: 'marks',
      Part: lazyRouteComponent(() => import('./ChannelSharing'), 'SharedMark'),
    },
  ],
  channelSettings: [lazyRouteComponent(() => import('./ChannelSharing'), 'ChannelSharing')],
  realtime: { keys: shareEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

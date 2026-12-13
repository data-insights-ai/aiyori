// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Memory in the app: a conversation's record (not for an end-to-end
// encrypted one) and its events.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { memoryEventKeys } from './realtime';

export const memory = {
  channelTabs: [
    {
      id: 'record',
      label: 'chat.details.record',
      shown: (channel) => !channel.encrypted,
      Tab: lazyRouteComponent(() => import('./ChannelRecord'), 'ChannelRecordTab'),
    },
  ],
  realtime: { keys: memoryEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

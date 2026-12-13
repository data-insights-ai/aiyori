// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Delivery in the app: the notices to add the app to the Home Screen and
// to turn on push on this device, the renewal of its push subscription,
// browser alerts, push and the digest in notify's settings page, and
// whether this device gets notifications by push.
import { lazyRouteComponent } from '@tanstack/react-router';

import type { FeatureManifest } from '../slots';
import { useReceivesPush } from './delivery';

export const delivery = {
  notices: [
    lazyRouteComponent(() => import('./hints/HomeScreenHint'), 'HomeScreenNotice'),
    lazyRouteComponent(() => import('./push/PushPrompt'), 'PushPrompt'),
  ],
  background: [lazyRouteComponent(() => import('./push'), 'KeepPush')],
  notificationSettings: [
    lazyRouteComponent(() => import('./BrowserAlerts'), 'BrowserAlerts'),
    lazyRouteComponent(() => import('./push'), 'PushPanel'),
    lazyRouteComponent(() => import('./DigestPanel'), 'DigestPanel'),
  ],
  pushReceivers: [useReceivesPush],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

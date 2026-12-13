// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Compliance in the app: privacy in the settings, retention in the
// administration and a channel's details, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute } from '../../app/baseRoutes';
import { manages } from '../chat/channels';
import type { FeatureManifest } from '../slots';
import { retentionKeys } from './realtime';

const privacyRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'privacy',
  component: lazyRouteComponent(() => import('./privacy/PrivacyPage'), 'PrivacyPage'),
});

const retentionRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'retention',
  component: lazyRouteComponent(() => import('./retention/RetentionPanel'), 'RetentionPanel'),
});

export const compliance = {
  settings: [
    { group: 'security', label: 'sections.settings.privacy', route: privacyRoute, guests: true },
  ],
  admin: [{ group: 'organization', label: 'compliance.retention.title', route: retentionRoute }],
  realtime: { keys: retentionKeys },
  // For a channel's owners and admins: shortening how long it keeps messages.
  channelTabs: [
    {
      id: 'retention',
      label: 'compliance.channel.button',
      // manages leaves out direct conversations, which follow the workspace.
      shown: manages,
      Tab: lazyRouteComponent(
        () => import('./retention/ChannelRetentionTab'),
        'ChannelRetentionTab',
      ),
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

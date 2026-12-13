// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Notifications in the app: the inbox, their settings and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { notifyEventKeys } from './realtime';

const inboxRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/',
  component: lazyRouteComponent(() => import('./inbox/InboxPage'), 'InboxPage'),
});

/** The inbox again, as the phone's "Activity" tab: its start screen is
 * the conversation list. */
const activityRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/activity',
  component: lazyRouteComponent(() => import('./inbox/InboxPage'), 'InboxPage'),
});

const notificationsRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'notifications',
  component: lazyRouteComponent(() => import('./preferences/SettingsPage'), 'SettingsPage'),
});

export const notify = {
  routes: [inboxRoute, activityRoute],
  settings: [
    {
      group: 'account',
      label: 'sections.settings.notifications',
      route: notificationsRoute,
      guests: true,
    },
  ],
  realtime: { keys: notifyEventKeys },
  channelHeader: [
    {
      place: 'marks',
      Part: lazyRouteComponent(() => import('./preferences/ChannelNotifyMenu'), 'MutedMark'),
    },
  ],
  channelMenu: [
    {
      Part: lazyRouteComponent(() => import('./preferences/ChannelNotifyMenu'), 'ChannelLevelMenu'),
    },
    {
      Part: lazyRouteComponent(() => import('./preferences/ChannelNotifyMenu'), 'ChannelPushMenu'),
    },
    {
      Part: lazyRouteComponent(
        () => import('./preferences/ChannelNotifyMenu'),
        'ChannelNotifyToggles',
      ),
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

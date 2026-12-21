// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Meetings in the app: the meeting tools in the administration (Google
// Meet's settings show on the google feature's Google Workspace page), /meet in the composer (with the person's Google
// accounts from Settings → Connectors), the tools' sign-in pages, and
// their events. A channel's feeds show on its
// Meetings tab, for its owners and admins.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, signedInRoute } from '../../app/baseRoutes';
import { manages } from '../chat/channels';
import { integrable } from '../integrations';
import type { FeatureManifest } from '../slots';
import { connectSearch } from './connections/connectSearch';
import { meetingEventKeys } from './realtime';

// A meeting tool sends the browser back here; connecting a channel
// finishes in the session that started it.
const meetingCallbackRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/meetings/callback',
  component: lazyRouteComponent(() => import('./feeds/MeetingCallback'), 'MeetingCallbackPage'),
});

// The server's /meet answer links here, and Google sends the browser back
// here: connect, then start the call.
const connectRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/meetings/connect',
  validateSearch: connectSearch,
  component: lazyRouteComponent(() => import('./connections/ConnectionPages'), 'ConnectPage'),
});

const meetingToolsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'meeting-tools',
  component: lazyRouteComponent(() => import('./apps'), 'MeetingApps'),
});

export const meetings = {
  routes: [meetingCallbackRoute, connectRoute],
  admin: [
    {
      group: 'records',
      label: 'meetings.app.title',
      route: meetingToolsRoute,
      after: 'google.workspace.title',
    },
  ],
  channelTabs: [
    {
      id: 'meetings',
      label: 'meetings.tab',
      shown: (channel, admin) => manages(channel, admin) && integrable(channel),
      Tab: lazyRouteComponent(() => import('./feeds'), 'ChannelMeetingsTab'),
    },
  ],
  composerActions: [() => import('./connections/composerAction').then((m) => m.meetAction)],
  realtime: { keys: meetingEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Chat in the app: its pages and its events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { detailsSearch } from './channels/details/detailsSearch';
import { channelSearch } from './conversation';
import { isPollParams } from './polls/pollParams';
import { chatEventKeys } from './realtime';

const channelsRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/channels',
  component: lazyRouteComponent(() => import('./channels/ChannelsPage'), 'ChannelsPage'),
});

const channelRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/channels/$channelId',
  validateSearch: channelSearch,
  // The conversation scrolls itself: the page is the window below the bar.
  staticData: { fillsPage: true },
  component: lazyRouteComponent(() => import('./conversation/ChannelRoute'), 'ChannelRoute'),
});

// A conversation's details: one page of tabs, each tab its own address.
const channelDetailsRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/channels/$channelId/details',
  component: lazyRouteComponent(
    () => import('./channels/details/ChannelDetailsRoute'),
    'ChannelDetailsRoute',
  ),
});

const channelDetailsIndexRoute = createRoute({
  getParentRoute: () => channelDetailsRoute,
  path: '/',
  component: lazyRouteComponent(
    () => import('./channels/details/ChannelDetailsRoute'),
    'ChannelDetailsTab',
  ),
});

const channelDetailsTabRoute = createRoute({
  getParentRoute: () => channelDetailsRoute,
  path: '$tab',
  validateSearch: detailsSearch,
  component: lazyRouteComponent(
    () => import('./channels/details/ChannelDetailsRoute'),
    'ChannelDetailsTab',
  ),
});

const directRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/direct/$userId',
  component: lazyRouteComponent(() => import('./conversation/DirectRoute'), 'DirectRoute'),
});

const messageRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/messages/$messageId',
  component: lazyRouteComponent(() => import('./threads/MessageRoute'), 'MessageRoute'),
});

const threadsRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/threads',
  component: lazyRouteComponent(() => import('./threads/ThreadsPage'), 'ThreadsPage'),
});

const savedRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/saved',
  component: lazyRouteComponent(() => import('./organizing/SavedPage'), 'SavedPage'),
});

// The admins' channel labels (ADR 0037).
const labelsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'labels',
  component: lazyRouteComponent(() => import('./labels/LabelsPanel'), 'LabelsPanel'),
});

export const chat = {
  admin: [{ group: 'organization', label: 'chat.labels.title', route: labelsRoute }],
  routes: [
    channelsRoute,
    channelRoute,
    channelDetailsRoute.addChildren([channelDetailsIndexRoute, channelDetailsTabRoute]),
    directRoute,
    messageRoute,
    threadsRoute,
    savedRoute,
  ],
  realtime: { keys: chatEventKeys },
  composerActions: [() => import('./polls').then((m) => m.pollAction)],
  // An encrypted channel's poll is sealed by the sealing slot's post.
  sealedComposerActions: [() => import('./polls').then((m) => m.pollAction)],
  // A poll in a document.
  liveBlocks: [
    {
      kind: 'poll',
      label: 'chat.poll.live.name',
      sealed: true,
      accepts: isPollParams,
      Block: lazyRouteComponent(() => import('./polls/PollBlock'), 'PollBlock'),
      Settings: lazyRouteComponent(() => import('./polls/PollBlock'), 'PollSettings'),
    },
  ],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

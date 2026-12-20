// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Scheduled messages in the app: their page, their sidebar entry, "Send
// later" in the composer, the notices of the messages the person's AI
// tools propose, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { scheduledEventKeys } from './realtime';
import { ScheduledItem } from './ScheduledItem';

const scheduledRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/scheduled',
  component: lazyRouteComponent(() => import('./ScheduledPage'), 'ScheduledPage'),
});

export const scheduledmessages = {
  routes: [scheduledRoute],
  sidebar: [ScheduledItem],
  // What the person's agents propose, for them alone to send or discard,
  // in Waiting for you, and the notice that leads there.
  notices: [lazyRouteComponent(() => import('./proposals'), 'ProposalNotices')],
  proposals: [
    {
      kind: 'message',
      Part: lazyRouteComponent(() => import('./proposals'), 'MessageProposalItem'),
    },
  ],
  realtime: { keys: scheduledEventKeys },
  composerActions: [() => import('./composerAction').then((m) => m.scheduleAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

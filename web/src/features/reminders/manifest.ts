// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Reminders in the app: their page, their sidebar entry, reminding oneself
// of a message, `/remind` in the composer, and their events.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { reminderEventKeys } from './realtime';
import { RemindersItem } from './RemindersItem';

const remindersRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/reminders',
  component: lazyRouteComponent(() => import('./RemindersPage'), 'RemindersPage'),
});

export const reminders = {
  routes: [remindersRoute],
  sidebar: [RemindersItem],
  messageMenu: [
    {
      submenu: 'schedule.reminders.remind',
      Part: lazyRouteComponent(() => import('./RemindMe'), 'RemindMeItems'),
    },
  ],
  realtime: { keys: reminderEventKeys },
  composerActions: [() => import('./composerAction').then((m) => m.remindAction)],
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

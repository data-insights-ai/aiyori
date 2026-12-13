// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Groups in the app: their section of the settings, the groups chat and
// notify mention, name and pick, and their event.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { groupDirectory, groupKeys } from './queries';

const groupsRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'groups',
  component: lazyRouteComponent(() => import('./GroupsPage'), 'GroupsPage'),
});

const groupEvents = new Set(['group.updated', 'group.member_added', 'group.member_removed']);

export const groups = {
  settings: [{ group: 'workspace', label: 'sections.settings.groups', route: groupsRoute }],
  groups: [groupDirectory],
  // A changed group makes the list of groups stale.
  // A group changed, or the reader joined or left one (on their own topic).
  realtime: { keys: (event) => (groupEvents.has(event.type) ? [groupKeys.all] : undefined) },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

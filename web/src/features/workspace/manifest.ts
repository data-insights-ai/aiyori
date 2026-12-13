// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workspace in the app: its internal hosts' and kill switches' sections of the
// administration, its events and mocks. Its settings and statistics show
// in identity's administration pages.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { workspaceKeys } from './queries';

const hostsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'hosts',
  component: lazyRouteComponent(() => import('./hosts'), 'AllowedHosts'),
});

const switchesRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'switches',
  component: lazyRouteComponent(() => import('./switches'), 'KillSwitches'),
});

export const workspace = {
  admin: [
    {
      group: 'organization',
      label: 'workspace.hosts.title',
      route: hostsRoute,
      after: 'identity.signOn.admin.title',
    },
    {
      group: 'organization',
      label: 'workspace.switches.title',
      route: switchesRoute,
      after: 'workspace.hosts.title',
    },
  ],
  // An admin changed the name, the logo or a setting: every page shows
  // them. A message, a file or a new person changes the statistics. An
  // admin changed the internal hosts or a kill switch: the admins' open
  // lists refetch.
  // After a resync all of them refetch.
  realtime: {
    keys: (event) => {
      if (event.type === 'workspace.updated') return [workspaceKeys.all];
      if (event.type === 'statistics.changed' || event.type === 'account.created')
        return [workspaceKeys.statistics];
      if (event.type === 'hosts.changed') return [workspaceKeys.hosts];
      if (event.type === 'switches.changed') return [workspaceKeys.switches];
      // A connection that came back without what it missed: the workspace,
      // its statistics and the internal hosts refetch.
      if (event.type === 'resync') return [workspaceKeys.all];
      return undefined;
    },
  },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

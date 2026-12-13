// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Identity in the app: signing in and joining, the person's devices and
// keys, the administration of people and sign-on, and its event.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, rootRoute, settingsRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { identityEventKeys } from './realtime';

const signInRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/sign-in',
  component: lazyRouteComponent(() => import('./signin/SignInPage'), 'SignInPage'),
});

const joinRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/join',
  component: lazyRouteComponent(() => import('./signin/JoinPage'), 'JoinPage'),
});

// The consent page of an MCP client (ADR 0035), in the signed-in frame:
// the authorization endpoint sends the browser here.
const connectRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/connect/$requestId',
  component: lazyRouteComponent(() => import('./connect/ConnectPage'), 'ConnectPage'),
});

// The authorization endpoint itself: the client's query starts the request.
const connectStartRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/connect',
  component: lazyRouteComponent(() => import('./connect/ConnectPage'), 'ConnectStartPage'),
});

const devicesRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'devices',
  component: lazyRouteComponent(() => import('./devices/DevicesPage'), 'DevicesPage'),
});

const myServiceAccountsRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'service-accounts',
  component: lazyRouteComponent(
    () => import('./serviceaccounts/MyServiceAccounts'),
    'MyServiceAccounts',
  ),
});

const apiKeysRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'api-keys',
  component: lazyRouteComponent(() => import('./keys/ApiKeysPage'), 'ApiKeysPage'),
});

const peopleRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'people',
  component: lazyRouteComponent(() => import('./accounts/AdminPage'), 'PeopleAdminPage'),
});

const serviceAccountsRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'service-accounts',
  component: lazyRouteComponent(() => import('./accounts/AdminPage'), 'ServiceAccountsAdminPage'),
});

const workspaceRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'workspace',
  component: lazyRouteComponent(() => import('./accounts/AdminPage'), 'WorkspaceAdminPage'),
});

const signOnRoute = createRoute({
  getParentRoute: () => adminRoute,
  path: 'sign-on',
  component: lazyRouteComponent(() => import('./signon/SignOnAdmin'), 'SignOnAdminPage'),
});

export const identity = {
  standalone: [signInRoute, joinRoute],
  routes: [connectRoute, connectStartRoute],
  settings: [
    { group: 'security', label: 'sections.settings.devices', route: devicesRoute, guests: true },
    { group: 'security', label: 'sections.settings.apiKeys', route: apiKeysRoute },
    {
      group: 'security',
      label: 'sections.settings.serviceAccounts',
      route: myServiceAccountsRoute,
    },
  ],
  admin: [
    { group: 'organization', label: 'sections.admin.people', route: peopleRoute },
    { group: 'organization', label: 'identity.service.title', route: serviceAccountsRoute },
    { group: 'organization', label: 'sections.admin.workspace', route: workspaceRoute },
    { group: 'organization', label: 'identity.signOn.admin.title', route: signOnRoute },
  ],
  // "Confirm it's you", while a change waits for a recent sign-in.
  // A connected tool asking to read for the person.
  notices: [lazyRouteComponent(() => import('./connect/OwnerAccessNotices'), 'OwnerAccessNotices')],
  background: [
    lazyRouteComponent(() => import('./confirm/ConfirmItsYouDialog'), 'ConfirmItsYouDialog'),
  ],
  realtime: { keys: identityEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

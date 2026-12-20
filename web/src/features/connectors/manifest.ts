// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Connectors in the app: Settings → Connectors (one's own), the page of
// Administration → AI with the catalog, the page an authorization server
// sends the browser back to, and their events. A channel's connectors show
// in the assistant feature's part of the Agents tab.
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { adminRoute, settingsRoute, signedInRoute } from '../../app/baseRoutes';
import type { FeatureManifest } from '../slots';
import { connectorEventKeys } from './realtime';

const connectorsPage = () => import('./ConnectorsPage');

// An authorization server sends the browser back here; the sign-in
// finishes in the session that started it.
const callbackRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/connectors/callback',
  component: lazyRouteComponent(() => import('./ConnectorCallback'), 'ConnectorCallbackPage'),
});

/** Settings → Connectors follows Settings → AI. */
const settings = [
  {
    group: 'account',
    label: 'sections.connectors',
    after: 'sections.settings.notifications',
    route: createRoute({
      getParentRoute: () => settingsRoute,
      path: 'connectors',
      component: lazyRouteComponent(connectorsPage, 'MyConnectorsPage'),
    }),
  },
] as const;

/** A page of Administration → AI, after the rules. */
const admin = [
  {
    group: 'organization',
    under: 'sections.ai',
    label: 'sections.connectors',
    after: 'sections.agentRules',
    route: createRoute({
      getParentRoute: () => adminRoute,
      path: 'ai/connectors',
      component: lazyRouteComponent(connectorsPage, 'OrganizationConnectorsPage'),
    }),
  },
] as const;

export const connectors = {
  routes: [callbackRoute],
  settings,
  admin,
  realtime: { keys: connectorEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;

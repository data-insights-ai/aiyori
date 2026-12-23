// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { QueryClient } from '@tanstack/react-query';
import {
  type ErrorComponentProps,
  type RouterHistory,
  createRoute,
  createRouter,
} from '@tanstack/react-router';

import type { FeatureManifest } from '../features/slots';
import {
  adminRoute,
  notFoundRoute,
  rootRoute,
  settingsRoute,
  signedInRoute,
  youRoute,
} from './baseRoutes';
import { features } from './features';
import { createQueryClient } from './queryClient';
import { followEntries } from '../ui/navigation/backStack';
import { PartFailure, reportFailure } from '../ui/PartBoundary';

// The routes come from the features' manifests. Each keeps its own type
// (a route created inline loses it, and with it every typed link and
// param), so the lists below are unions of the features' routes. Pages
// load with their route, so the first chunk holds only the frame.
type Features = (typeof features)[number];
type RoutesOf<K extends 'routes' | 'standalone'> = Features extends infer F
  ? F extends { [k in K]: readonly (infer R)[] }
    ? R
    : never
  : never;
type SectionRoutesOf<K extends 'settings' | 'admin'> = Features extends infer F
  ? F extends { [k in K]: readonly (infer S)[] }
    ? S extends { route: infer R }
      ? R
      : never
    : never
  : never;

function routesOf<K extends 'routes' | 'standalone'>(key: K) {
  return features.flatMap((f: FeatureManifest) => f[key] ?? []) as RoutesOf<K>[];
}

function sectionRoutesOf<K extends 'settings' | 'admin'>(key: K) {
  return features.flatMap((f: FeatureManifest) =>
    (f[key] ?? []).map((s) => s.route),
  ) as SectionRoutesOf<K>[];
}

/** The page of sections' own address shows its first section on a wide
 * page (and the navigation alone on a narrow one). */
function firstSection(parent: typeof settingsRoute | typeof adminRoute, key: 'settings' | 'admin') {
  const [first] = sectionRoutesOf(key);
  return createRoute({
    getParentRoute: () => parent,
    path: '/',
    ...(first?.options.component && { component: first.options.component }),
  });
}

/** The app's routes, for the router below and for tests on a memory history. */
export const routeTree = rootRoute.addChildren([
  signedInRoute.addChildren([
    ...routesOf('routes'),
    youRoute,
    settingsRoute.addChildren([
      firstSection(settingsRoute, 'settings'),
      ...sectionRoutesOf('settings'),
    ]),
    adminRoute.addChildren([firstSection(adminRoute, 'admin'), ...sectionRoutesOf('admin')]),
    notFoundRoute,
  ]),
  ...routesOf('standalone'),
]);

/** The app's data cache, shared by its components and its route guards. */
export const queryClient = createQueryClient();

/** A page that fails shows the parts' fallback in its place, inside the
 * shell (a failed shell in the frame's place); leaving it tries again. */
function PageFailure({ error }: ErrorComponentProps) {
  return <PartFailure error={error} />;
}

/** The app's router: on the browser's history, or a test's. */
export function createAppRouter(client: QueryClient, history?: RouterHistory) {
  return createRouter({
    routeTree,
    context: { queryClient: client },
    defaultErrorComponent: PageFailure,
    defaultOnCatch: reportFailure,
    ...(history && { history }),
  });
}

export const router = createAppRouter(queryClient);

// Back arrows go back to the entry below when it is their level (backStack.ts).
followEntries(router.history);

declare module '@tanstack/react-router' {
  interface Register {
    router: typeof router;
  }
}

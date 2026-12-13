// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { render } from '@testing-library/react';
import type { RouteComponent } from '@tanstack/react-router';
import type { ReactNode } from 'react';

import { createQueryClient } from '../app/queryClient';

/** Renders pages, each at its route path, opened at path with a fresh
 * query client; beside is mounted next to the router (a realtime topic).
 * A feature's test mounts only its own pages, never the app shell. */
export function renderRoutes(
  path: string,
  pages: Record<string, RouteComponent>,
  beside?: ReactNode,
) {
  const root = createRootRoute();
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: [path] }),
    routeTree: root.addChildren(
      Object.entries(pages).map(([route, component]) =>
        createRoute({ getParentRoute: () => root, path: route, component }),
      ),
    ),
  });
  const view = render(
    <QueryClientProvider client={createQueryClient()}>
      {beside}
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return Object.assign(router, { unmount: view.unmount });
}

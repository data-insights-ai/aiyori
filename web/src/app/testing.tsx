// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Test helper for the whole app: its routes on a memory history.
import { createMemoryHistory } from '@tanstack/react-router';
import { render } from '@testing-library/react';

import { resetIdentityMock } from '../features/identity/mocks/identity';
import { App } from './App';
import { createQueryClient } from './queryClient';
import { createAppRouter } from './router';

/** The whole app at path, signed in as Ada, an admin, unless a test answers /me itself. */
export function renderApp(path: string) {
  resetIdentityMock(true);
  const queryClient = createQueryClient();
  const router = createAppRouter(queryClient, createMemoryHistory({ initialEntries: [path] }));
  render(<App router={router} queryClient={queryClient} />);
  return router;
}

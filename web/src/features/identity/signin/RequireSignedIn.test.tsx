// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import i18next from 'i18next';
import { QueryClientProvider } from '@tanstack/react-query';
import {
  Outlet,
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';

import { createQueryClient } from '../../../app/queryClient';
import { identityKeys } from '..';
import { resetIdentityMock } from '../mocks/identity';
import { RequireSignedIn } from './RequireSignedIn';

function renderGuarded() {
  const root = createRootRoute({ component: Outlet });
  const page = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <RequireSignedIn offline={<p>offline</p>}>{(me) => <p>{me.displayName}</p>}</RequireSignedIn>
    ),
  });
  const signIn = createRoute({
    getParentRoute: () => root,
    path: '/sign-in',
    component: () => <p>sign in</p>,
  });
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/'] }),
    routeTree: root.addChildren([page, signIn]),
  });
  const queryClient = createQueryClient();
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return queryClient;
}

test('a session that ended sends to sign in and clears the worker caches', async () => {
  const remove = vi.fn(() => Promise.resolve(true));
  vi.stubGlobal('caches', { keys: () => Promise.resolve(['aiyori-shell-1']), delete: remove });
  resetIdentityMock(false);
  renderGuarded();
  expect(await screen.findByText('sign in')).toBeInTheDocument();
  await waitFor(() => {
    expect(remove).toHaveBeenCalledWith('aiyori-shell-1');
  });
});

// Another tab signed in as Bob while this one's session ended quietly:
// the page shows Bob only once nothing of the first account is cached.
test('another person found signed in sees nothing of the first account', async () => {
  resetIdentityMock(true);
  const queryClient = renderGuarded();
  const me = await waitFor(() => {
    const data = queryClient.getQueryData<{ id: string; displayName: string }>(identityKeys.me);
    if (!data) throw new Error('not signed in yet');
    return data;
  });
  expect(await screen.findByText(me.displayName)).toBeInTheDocument();
  const privateMessages = ['chat', 'messages', 'leadership'];
  queryClient.setQueryData(privateMessages, {
    pages: [{ items: [{ body: 'the board meets on Friday' }] }],
  });
  act(() => {
    queryClient.setQueryData(identityKeys.me, { ...me, id: 'bob', displayName: 'Bob' });
  });
  expect(screen.queryByText('Bob')).not.toBeInTheDocument();
  expect(await screen.findByText('Bob')).toBeInTheDocument();
  expect(queryClient.getQueryData(privateMessages)).toBeUndefined();
});

// A language whose texts do not load stands in for a chunk that failed:
// the page offers to try again, in the texts it has (its key's last part).
test('texts that did not load offer to try again', async () => {
  await i18next.changeLanguage('xx');
  resetIdentityMock(true);
  renderGuarded();
  expect(await screen.findByRole('button', { name: 'retry' })).toBeInTheDocument();
});

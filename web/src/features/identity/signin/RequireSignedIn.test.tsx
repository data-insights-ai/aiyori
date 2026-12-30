// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import i18next from 'i18next';
import { HttpResponse, http } from 'msw';
import { QueryClientProvider } from '@tanstack/react-query';
import {
  Outlet,
  RouterProvider,
  createBrowserHistory,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  lazyRouteComponent,
} from '@tanstack/react-router';
import { act, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { Unreachable } from '../../../api/problem';
import { createQueryClient } from '../../../app/queryClient';
import { server } from '../../../mocks/server';
import { accountSignal, identityKeys } from '..';
import { resetIdentityMock } from '../mocks/identity';
import { afterSignIn } from '../afterSignIn';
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

/** The guarded page as it shows Ada, who is signed in. */
async function signedInAsAda() {
  resetIdentityMock(true);
  const queryClient = renderGuarded();
  const me = await waitFor(() => {
    const data = queryClient.getQueryData<{ id: string; displayName: string }>(identityKeys.me);
    if (!data) throw new Error('not signed in yet');
    return data;
  });
  expect(await screen.findByText(me.displayName)).toBeInTheDocument();
  return { queryClient, me };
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
  const { queryClient, me } = await signedInAsAda();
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

// The tabs share the session's cookie: once Bob signed in in another tab,
// this one's requests are his, before the server is asked again who it is.
test('a tab that hears of another person ends the account and shows them', async () => {
  const { queryClient, me } = await signedInAsAda();
  queryClient.setQueryData(['chat', 'messages', 'leadership'], { pages: [] });
  const account = accountSignal();
  const ended = new Promise((resolve) => {
    account.addEventListener('abort', resolve);
  });
  const otherTab = new BroadcastChannel('aiyori-account');
  onTestFinished(() => {
    otherTab.close();
  });
  server.use(
    http.get('/api/v1/me', () => HttpResponse.json({ ...me, id: 'bob', displayName: 'Bob' })),
  );
  otherTab.postMessage('bob');
  await ended;
  expect(await screen.findByText('Bob')).toBeInTheDocument();
  expect(queryClient.getQueryData(['chat', 'messages', 'leadership'])).toBeUndefined();
});

test('a tab of the same person changes nothing', async () => {
  const { me } = await signedInAsAda();
  const account = accountSignal();
  const otherTab = new BroadcastChannel('aiyori-account');
  const heard = new BroadcastChannel('aiyori-account');
  onTestFinished(() => {
    otherTab.close();
    heard.close();
  });
  const delivered = new Promise((resolve) => {
    heard.onmessage = resolve;
  });
  otherTab.postMessage(me.id);
  await delivered;
  expect(account.aborted).toBe(false);
  expect(screen.getByText(me.displayName)).toBeInTheDocument();
});

// The authorization endpoint's page with the query of an MCP client: the
// sign-in page is a chunk of its own, and until it is there the guard
// renders on, at the sign-in's address already.
test('the page asked for is kept while the sign-in page still loads', async () => {
  resetIdentityMock(false);
  const asked = '/connect?response_type=code&client_id=desk&state=a%2Bb%20c';
  window.history.replaceState(null, '', asked);
  let load: () => void = () => undefined;
  const chunk = new Promise<{ SignIn: () => ReactNode }>((resolve) => {
    load = () => {
      resolve({ SignIn: () => <p>sign in</p> });
    };
  });
  const root = createRootRoute({ component: Outlet });
  const history = createBrowserHistory();
  onTestFinished(() => {
    history.destroy();
  });
  const router = createRouter({
    history,
    routeTree: root.addChildren([
      createRoute({
        getParentRoute: () => root,
        path: '/connect',
        component: () => (
          <RequireSignedIn offline={<p>offline</p>}>
            {(me) => <p>{me.displayName}</p>}
          </RequireSignedIn>
        ),
      }),
      createRoute({
        getParentRoute: () => root,
        path: '/sign-in',
        component: lazyRouteComponent(() => chunk, 'SignIn'),
      }),
    ]),
  });
  const queryClient = createQueryClient();
  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await waitFor(() => {
    expect(window.location.pathname).toBe('/sign-in');
  });
  // Who is signed in is asked again meanwhile (realtime's resync).
  await act(() => queryClient.resetQueries({ queryKey: identityKeys.me }));
  load();
  expect(await screen.findByText('sign in')).toBeInTheDocument();
  expect(afterSignIn('ada')).toBe(asked);
});

// A drop of the network while the page asks again who is signed in (as
// realtime's resync does) put "Something went wrong" in the whole app's
// place until a reload. The person shown stays; only a page that knows
// nobody yet says the server could not be reached.
test('a failed refetch of who is signed in leaves the app as it is', async () => {
  const { queryClient, me } = await signedInAsAda();
  server.use(http.get('/api/v1/me', () => HttpResponse.error()));
  await act(() => queryClient.refetchQueries({ queryKey: identityKeys.me }));
  expect(queryClient.getQueryState(identityKeys.me)?.status).toBe('error');
  expect(screen.getByText(me.displayName)).toBeInTheDocument();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

// A proxy that asks for a sign-in of its own says nothing of the person's
// session here: taken for signed out, the page would drop what they wrote
// and did not send yet.
test('a proxy’s 401 signs nobody out and keeps what the browser holds of the person', async () => {
  const { queryClient, me } = await signedInAsAda();
  const unsent = `aiyori.document.${me.id}`;
  localStorage.setItem(unsent, 'not sent yet');
  onTestFinished(() => {
    localStorage.removeItem(unsent);
  });
  server.use(
    http.get('/api/v1/me', () => HttpResponse.json({ error: 'log in first' }, { status: 401 })),
  );
  await act(() => queryClient.refetchQueries({ queryKey: identityKeys.me }));
  expect(queryClient.getQueryState(identityKeys.me)?.error).toBeInstanceOf(Unreachable);
  expect(screen.getByText(me.displayName)).toBeInTheDocument();
  expect(localStorage.getItem(unsent)).toBe('not sent yet');
});

test('who is signed in that could not be asked says the server could not be reached', async () => {
  server.use(http.get('/api/v1/me', () => HttpResponse.error()));
  renderGuarded();
  expect(
    await screen.findByText(
      'Aiyori cannot reach the server. It tries again when the connection is back.',
    ),
  ).toBeInTheDocument();
});

// A language whose texts do not load stands in for a chunk that failed:
// the page offers to try again, in the texts it has (its key's last part).
test('texts that did not load offer to try again', async () => {
  await i18next.changeLanguage('xx');
  resetIdentityMock(true);
  renderGuarded();
  expect(await screen.findByRole('button', { name: 'retry' })).toBeInTheDocument();
});

test('a session that ended while the app was closed leaves no number on its icon', async () => {
  resetIdentityMock(false);
  const clearAppBadge = vi.fn(() => Promise.resolve());
  Object.assign(navigator, { clearAppBadge });
  onTestFinished(() => {
    Reflect.deleteProperty(navigator, 'clearAppBadge');
  });
  renderGuarded();
  expect(await screen.findByText('sign in')).toBeInTheDocument();
  expect(clearAppBadge).toHaveBeenCalled();
});

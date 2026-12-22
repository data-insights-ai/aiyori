// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { HttpResponse, http } from 'msw';
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { general } from '../features/chat/testing';
import { ceremonies } from '../features/identity/webauthn';
import { onForgetDevice, onSignOut } from '../features/identity';
import { signOutWait } from '../features/identity/signOut';
import { mockAccounts, mockMeAs } from '../features/identity/mocks/identity';
import { server } from '../mocks/server';
import { renderApp } from './testing';

// The server: without a session it answers only who is signed in (nobody)
// and the operations that need none (security: [] in the contract).
const open =
  /^\/api\/v1\/(me|login(\/options)?|logout|workspace(\/logo)?|sign-on(\/.*)?|demo\/visits)$/;
function refuseWithoutSession() {
  let session = true;
  server.use(
    http.all('/api/v1/*', ({ request }) => {
      const path = new URL(request.url).pathname;
      if (path === '/api/v1/logout') session = false;
      if (path === '/api/v1/login') session = true;
      if (session || open.test(path)) return undefined;
      return HttpResponse.json(
        { type: 'about:blank', title: 'Unauthorized', status: 401 },
        { status: 401 },
      );
    }),
  );
}

/** A browser whose IndexedDB deletes at once; the names it deleted. */
function deletedDatabases(): string[] {
  const deleted: string[] = [];
  vi.stubGlobal('indexedDB', {
    deleteDatabase: (name: string) => {
      deleted.push(name);
      const request = {} as IDBOpenDBRequest;
      queueMicrotask(() => {
        request.onsuccess?.(new Event('success'));
      });
      return request;
    },
  });
  return deleted;
}

// Signs out through the account menu in the workspace's navigation.
async function signOut(name: string, item = 'Sign out') {
  const nav = await screen.findByRole('navigation', { name: 'Workspace' });
  await userEvent.click(within(nav).getByRole('button', { name, description: 'Your account' }));
  await userEvent.click(await screen.findByRole('menuitem', { name: item }));
}

test('signing out and in again in the same tab shows the conversations, titled anew', async () => {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  refuseWithoutSession();
  const router = renderApp(`/channels/${general}`);
  expect(await screen.findByText('Who writes the release notes this time?')).toBeInTheDocument();
  await waitFor(() => {
    expect(document.title).toBe('#general · Aiyori');
  });

  await signOut(ada.displayName);
  const signIn = await screen.findByRole('button', { name: 'Sign in with a passkey' });
  expect(document.title).toBe('Sign in · Aiyori');

  vi.spyOn(ceremonies, 'getPasskey').mockResolvedValueOnce({ id: 'credential' });
  await userEvent.click(signIn);
  const again = await screen.findByRole('navigation', { name: 'Workspace' });
  const channels = within(again).getByRole('group', { name: 'Channels' });
  await userEvent.click(await within(channels).findByRole('link', { name: /^general/ }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe(`/channels/${general}`);
  });
  expect(await screen.findByText('Who writes the release notes this time?')).toBeInTheDocument();
});

test('signing out forgets the person’s entries in this browser and keeps the device’s choices', async () => {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  refuseWithoutSession();
  localStorage.setItem('aiyori.recentEmoji', '["tada"]');
  localStorage.setItem(`aiyori.pickerTab.${ada.id}`, 'gif');
  localStorage.setItem('aiyori.timeZoneOffer', 'Europe/Vienna>Asia/Tokyo');
  localStorage.setItem('aiyori.threadWidth', '420');
  localStorage.setItem('aiyori.pushHint', 'never');
  localStorage.setItem('elsewhere', 'kept');
  sessionStorage.setItem('aiyori.chunkReload.gone', '1');
  renderApp(`/channels/${general}`);
  await signOut(ada.displayName);
  await screen.findByRole('button', { name: 'Sign in with a passkey' });
  await waitFor(() => {
    expect(localStorage.getItem('aiyori.recentEmoji')).toBeNull();
  });
  expect(localStorage.getItem(`aiyori.pickerTab.${ada.id}`)).toBeNull();
  expect(localStorage.getItem('aiyori.timeZoneOffer')).toBeNull();
  expect(localStorage.getItem('aiyori.threadWidth')).toBe('420');
  expect(localStorage.getItem('aiyori.pushHint')).toBe('never');
  expect(localStorage.getItem('elsewhere')).toBe('kept');
  expect(sessionStorage.getItem('aiyori.chunkReload.gone')).toBe('1');
});

test('signing out and forgetting the device deletes its encryption stores, and again once signed out', async () => {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  refuseWithoutSession();
  const deleted = deletedDatabases();
  renderApp(`/channels/${general}`);
  await signOut(ada.displayName, 'Sign out and forget this device');
  await screen.findByRole('button', { name: 'Sign in with a passkey' });
  const stores = [`aiyori-e2ee-${ada.id}`, `aiyori-sealed-${ada.id}`];
  await vi.waitFor(() => {
    expect(deleted).toEqual([...stores, ...stores]);
  });
  vi.unstubAllGlobals();
});

test('a guest’s sign-out forgets the device without asking, even when it was not revoked', async () => {
  refuseWithoutSession();
  // A forgetter whose revocation failed: it asks before it deletes.
  const answers: string[] = [];
  const stop = onForgetDevice(async (_, confirmLoss) => {
    answers.push(await confirmLoss());
    return 'done';
  });
  renderApp('/');
  mockMeAs('guest');
  const [gus] = mockAccounts();
  if (!gus) throw new Error('no mock account');
  await signOut(gus.displayName);
  await screen.findByRole('button', { name: 'Sign in with a passkey' });
  expect(answers).toEqual(['forget']);
  expect(screen.queryByRole('dialog')).toBeNull();
  stop();
});

test.each(['Sign out', 'Sign out and forget this device'])(
  '%s ends what a feature keeps for a signed-in browser, and waits for no answer',
  async (item) => {
    const [ada] = mockAccounts();
    if (!ada) throw new Error('no mock account');
    refuseWithoutSession();
    deletedDatabases();
    const { ms } = signOutWait;
    signOutWait.ms = 1;
    onTestFinished(() => {
      signOutWait.ms = ms;
    });
    const ended: string[] = [];
    const step = (name: string) => ({
      signedOut: () => Promise.resolve(ended.push(name)),
      stillSignedIn: () => Promise.reject(new Error('still signed in')),
    });
    onTestFinished(onSignOut(() => Promise.resolve(step('push'))));
    onTestFinished(onSignOut(() => Promise.reject(new Error('unreachable'))));
    onTestFinished(onSignOut(() => new Promise(() => undefined)));
    renderApp(`/channels/${general}`);
    await signOut(ada.displayName, item);
    await screen.findByRole('button', { name: 'Sign in with a passkey' });
    expect(ended).toEqual(['push']);
  },
);

/** Ada asks to sign out and forget this device, whose device was not
 * revoked, so she is asked; whose device was deleted, as it happened. */
async function askLoss() {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  refuseWithoutSession();
  const deleted: string[] = [];
  const stop = onForgetDevice(async (userId, confirmLoss) => {
    const answer = await confirmLoss();
    if (answer === 'forget') deleted.push(userId);
    return answer === 'cancel' ? 'cancelled' : 'done';
  });
  onTestFinished(stop);
  renderApp(`/channels/${general}`);
  await signOut(ada.displayName, 'Sign out and forget this device');
  return {
    ask: await screen.findByRole('dialog', { name: 'Forget this device anyway?' }),
    deleted,
  };
}

test('a member asked before losing messages can only sign out, and nothing is deleted', async () => {
  const { ask, deleted } = await askLoss();
  await userEvent.click(within(ask).getByRole('button', { name: 'Only sign out' }));
  await screen.findByRole('button', { name: 'Sign in with a passkey' });
  expect(deleted).toEqual([]);
});

test.each([
  ['Escape', () => userEvent.keyboard('{Escape}')],
  [
    'Cancel',
    async () => {
      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    },
  ],
])(
  'a member who closes the question with %s stays signed in, and nothing is deleted',
  async (_, close) => {
    const { deleted } = await askLoss();
    await close();
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(screen.getByRole('navigation', { name: 'Workspace' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sign in with a passkey' })).toBeNull();
    expect(deleted).toEqual([]);
  },
);

/** Signs ada out with "forget this device" while /logout fails (503),
 * and /me answers afterwards as `me` says (the mock: still signed in). */
async function failedSignOut(me?: () => Response) {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  let loggingOut = false;
  server.use(
    http.post('/api/v1/logout', () => {
      loggingOut = true;
      return HttpResponse.json(
        { type: 'about:blank', title: 'Unavailable', status: 503 },
        { status: 503 },
      );
    }),
    http.get('/api/v1/me', () => (loggingOut && me ? me() : undefined)),
  );
  const deleted = deletedDatabases();
  renderApp(`/channels/${general}`);
  await signOut(ada.displayName, 'Sign out and forget this device');
  await waitFor(() => {
    expect(loggingOut).toBe(true);
  });
  return { ada, deleted };
}

test('a sign-out that fails while the server says the person is still signed in lets them set the device up again', async () => {
  await failedSignOut();
  await waitFor(() => {
    expect(localStorage.getItem('aiyori.forgottenDevice')).toBeNull();
  });
  expect(screen.getByRole('navigation', { name: 'Workspace' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Sign in with a passkey' })).toBeNull();
});

test('a sign-out that fails while the server says nobody is signed in keeps the device forgotten and deletes it again', async () => {
  const { ada, deleted } = await failedSignOut(() =>
    HttpResponse.json({ type: 'about:blank', title: 'Unauthorized', status: 401 }, { status: 401 }),
  );
  await screen.findByRole('button', { name: 'Sign in with a passkey' });
  const stores = [`aiyori-e2ee-${ada.id}`, `aiyori-sealed-${ada.id}`];
  await waitFor(() => {
    expect(deleted).toEqual([...stores, ...stores]);
  });
  expect(localStorage.getItem('aiyori.forgottenDevice')).not.toBeNull();
});

test('a sign-out that fails takes back what a feature ended', async () => {
  const back: string[] = [];
  onTestFinished(
    onSignOut(() =>
      Promise.resolve({
        signedOut: () => Promise.reject(new Error('signed out')),
        stillSignedIn: () => Promise.resolve(back.push('push')),
      }),
    ),
  );
  await failedSignOut();
  await waitFor(() => {
    expect(back).toEqual(['push']);
  });
});

test('a sign-out that fails while the server cannot be asked keeps the device forgotten', async () => {
  await failedSignOut(() => HttpResponse.error());
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).toBeNull();
  });
  expect(localStorage.getItem('aiyori.forgottenDevice')).not.toBeNull();
});

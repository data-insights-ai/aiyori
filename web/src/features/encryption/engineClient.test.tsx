// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createQueryClient } from '../../app/queryClient';
import { type LossAnswer, endAccount, forgetAccount } from '../identity';
import { render } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { HttpResponse, http } from 'msw';

import { server } from '../../mocks/server';

import {
  activeEngine,
  engineOf,
  forgetEngines,
  forgetThisDevice,
  lostEngines,
  signedInAgain,
} from './engineClient';
import { isForgotten, markForgotten } from './forgottenDevice';
import { encryptionKeys } from './keys';
import { marksOf } from './sealedChannels';
import { StoreWatch } from './storeWatch';

/** The crypto workers the page started, and which of them ended. */
const workers: { name: string; ended: boolean }[] = [];
/** Plays a message of the worker started last. */
let say: (data: unknown) => void = () => undefined;
/** How the worker answers a call; by default it never does. */
let answer: (call: { id: number; op: string }) => unknown = () => undefined;
class FakeWorker {
  onmessage: ((event: MessageEvent) => void) | null = null;
  private readonly entry: { name: string; ended: boolean };
  constructor(_url: URL, options: { name: string }) {
    this.entry = { name: options.name, ended: false };
    workers.push(this.entry);
    say = (data) => this.onmessage?.(new MessageEvent('message', { data }));
  }
  postMessage(m: { kind: string; id: number; op: string }) {
    if (m.kind !== 'call') return;
    const reply = answer(m);
    if (reply !== undefined)
      queueMicrotask(() => {
        say({ kind: 'result', id: m.id, ...(reply as object) });
      });
  }
  terminate() {
    this.entry.ended = true;
  }
}

beforeEach(() => {
  workers.length = 0;
  vi.stubGlobal('Worker', FakeWorker);
});

afterEach(() => {
  answer = () => undefined;
  forgetEngines();
  vi.unstubAllGlobals();
});

test('a store that vanished while open ends its engine, and the page reads the device anew', async () => {
  const queryClient = createQueryClient();
  queryClient.setQueryData(encryptionKeys.status, { device: true });
  render(
    <QueryClientProvider client={queryClient}>
      <StoreWatch />
    </QueryClientProvider>,
  );
  const before = engineOf('ada');
  const asked = before.status();
  const lost = lostEngines.get();
  say({ kind: 'vanished' });
  expect(lostEngines.get()).toBe(lost + 1);
  expect(workers[0]?.ended).toBe(true);
  await expect(asked).rejects.toThrow('nobody is signed in');
  expect(queryClient.getQueryState(encryptionKeys.status)?.isInvalidated).toBe(true);
  // The next engine starts on the store as it is now: empty.
  expect(engineOf('ada')).not.toBe(before);
  expect(workers.map((w) => w.ended)).toEqual([true, false]);
});

test('signing out and in as someone else leaves no engine of the first person', async () => {
  const queryClient = createQueryClient();
  const ada = engineOf('ada');
  const asked = ada.status();
  expect(workers).toEqual([{ name: 'aiyori-crypto:ada', ended: false }]);

  await forgetAccount(queryClient, true); // signed out
  expect(workers).toEqual([{ name: 'aiyori-crypto:ada', ended: true }]);
  await expect(asked).rejects.toThrow('nobody is signed in');
  // Held across the sign-out, as a mutation holds it over a passkey dialog.
  await expect(ada.status()).rejects.toThrow('nobody is signed in');
  expect(() => activeEngine()).toThrow('nobody is signed in');

  await forgetAccount(queryClient, true); // signed in as Bob
  expect(engineOf('bob')).toBe(activeEngine());
  expect(workers.filter((w) => !w.ended).map((w) => w.name)).toEqual(['aiyori-crypto:bob']);
  // Ada signing in again gets a new engine, not the one that ended.
  expect(engineOf('ada')).not.toBe(ada);
});

// Another tab signed in as Bob: until the server says so here, the cookie is
// Bob's already, and nothing of Ada's engine may go out under it.
test('an account that ends stops its engine at once, and keeps the device', async () => {
  const deleteDatabase = vi.fn();
  vi.stubGlobal('indexedDB', { deleteDatabase });
  const requested = vi.fn();
  server.use(
    http.all('/api/v1/*', () => {
      requested();
      return HttpResponse.json({});
    }),
  );
  const asked = engineOf('ada').status();
  endAccount();
  expect(workers).toEqual([{ name: 'aiyori-crypto:ada', ended: true }]);
  await expect(asked).rejects.toMatchObject({ name: 'AbortError' });
  // What the worker had asked for before it was stopped.
  say({ kind: 'server', id: 0, method: 'me', args: [] });
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(requested).not.toHaveBeenCalled();
  expect(() => activeEngine()).toThrow('nobody is signed in');
  expect(deleteDatabase).not.toHaveBeenCalled();
  expect(isForgotten('ada')).toBe(false);

  // Ada again: a new engine on the store that stayed.
  answer = () => ({ value: 'set up' });
  await expect(engineOf('ada').status()).resolves.toBe('set up');
  expect(workers.map((w) => w.ended)).toEqual([true, false]);
});

/** Forgets ada's device with the engine answering removeThisDevice as
 * given and the person answering the question as given; what happened,
 * in order. */
async function forget(
  removal: { value: string } | { error: { name: string; message: string } },
  said: LossAnswer,
) {
  const steps: string[] = [];
  answer = ({ op }) => {
    steps.push(op);
    return removal;
  };
  vi.stubGlobal('indexedDB', {
    deleteDatabase: (name: string) => {
      steps.push(`delete ${name}`);
      const request = {} as IDBOpenDBRequest;
      queueMicrotask(() => {
        request.onsuccess?.(new Event('success'));
      });
      return request;
    },
  });
  const done = await forgetThisDevice('ada', () => {
    steps.push('ask');
    return Promise.resolve(said);
  });
  steps.push(typeof done === 'function' ? 'forgotten' : done);
  return steps;
}

const deletes = ['delete aiyori-e2ee-ada', 'delete aiyori-sealed-ada'];

test('a device the server revoked is deleted after the revocation, without asking', async () => {
  expect(await forget({ value: 'revoked' }, 'keep')).toEqual([
    'removeThisDevice',
    ...deletes,
    'forgotten',
  ]);
});

test('a device that was not revoked is kept when the person cancels, and the sign-out stops', async () => {
  expect(await forget({ value: 'notRevoked' }, 'cancel')).toEqual([
    'removeThisDevice',
    'ask',
    'cancelled',
  ]);
});

test('a device that was not revoked (no current backup key, a full or stale backup) is deleted only on yes', async () => {
  expect(await forget({ value: 'notRevoked' }, 'keep')).toEqual([
    'removeThisDevice',
    'ask',
    'done',
  ]);
  expect(await forget({ value: 'notRevoked' }, 'forget')).toEqual([
    'removeThisDevice',
    'ask',
    ...deletes,
    'forgotten',
  ]);
});

test('a revocation the server refused asks before anything is deleted', async () => {
  const refused = { error: { name: 'Refused', message: 'gone' } };
  expect(await forget(refused, 'keep')).toEqual(['removeThisDevice', 'ask', 'done']);
});

test('a forgotten device opens no database again until its person signs in, in any tab', async () => {
  const queryClient = createQueryClient();
  const steps = await forget({ value: 'revoked' }, 'keep');
  expect(steps).toEqual(['removeThisDevice', ...deletes, 'forgotten']);
  const started = workers.length;

  // The page still shows ada until the sign-out returns, and another tab
  // whose store vanished asks for the next engine at once.
  await expect(engineOf('ada').status()).rejects.toThrow('this device was forgotten');
  await expect(marksOf('ada')).rejects.toThrow('this device was forgotten');
  expect(workers.length).toBe(started);
  expect(isForgotten('ada')).toBe(true);

  // Once signed out, the databases go again, should anything have opened them.
  steps.length = 0;
  await forgetAccount(queryClient, true);
  await vi.waitFor(() => {
    expect(steps).toEqual(deletes);
  });
  await expect(engineOf('ada').status()).rejects.toThrow('this device was forgotten');

  // Signing in sets the device up anew.
  await forgetAccount(queryClient);
  engineOf('ada');
  expect(workers.map((w) => w.name).slice(started)).toEqual(['aiyori-crypto:ada']);
});

test('a sign-in that returns on a new page load lets a forgotten device be set up again', () => {
  markForgotten('ada', 1000);
  const lost = lostEngines.get();
  // What the page fetched before the device was forgotten changes nothing.
  signedInAgain('ada', 999);
  expect(isForgotten('ada')).toBe(true);
  expect(workers).toEqual([]);
  // A sign-on comes back on a new page, which asks who is signed in.
  signedInAgain('ada', 1000);
  expect(isForgotten('ada')).toBe(false);
  expect(lostEngines.get()).toBe(lost + 1);
  engineOf('ada');
  expect(workers.map((w) => w.name)).toEqual(['aiyori-crypto:ada']);
});

test('a failed sign-out takes the forgetting back only on the server’s word that the same person is still signed in', async () => {
  answer = () => ({ value: 'revoked' });
  vi.stubGlobal('indexedDB', {
    deleteDatabase: () => {
      const request = {} as IDBOpenDBRequest;
      queueMicrotask(() => {
        request.onsuccess?.(new Event('success'));
      });
      return request;
    },
  });
  const before = Date.now();
  const back = await forgetThisDevice('ada', () => Promise.resolve('forget'));
  if (typeof back !== 'function') throw new Error('nothing to take back');
  back('bob', Date.now() + 1);
  back('ada', before - 1);
  expect(isForgotten('ada')).toBe(true);
  await expect(engineOf('ada').status()).rejects.toThrow('this device was forgotten');
  back('ada', Date.now() + 1);
  expect(isForgotten('ada')).toBe(false);
  engineOf('ada');
  expect(workers.at(-1)).toEqual({ name: 'aiyori-crypto:ada', ended: false });
});

test('while one tab signs out of a forgotten device, another tab closes its databases and opens none, whatever either tab hears', async () => {
  const queryClient = createQueryClient();
  // The other tab: its own engines, the same localStorage; ada's open.
  vi.resetModules();
  const other = await import('./engineClient');
  other.engineOf('ada');
  const theirs = workers.at(-1);
  expect(theirs).toEqual({ name: 'aiyori-crypto:ada', ended: false });

  const steps = await forget({ value: 'revoked' }, 'keep');
  // The browser tells the other tab of the mark; its open database would
  // hold up the deletion.
  window.dispatchEvent(new StorageEvent('storage', { key: 'aiyori.forgottenDevice' }));
  expect(theirs?.ended).toBe(true);
  const started = workers.length;

  // Both tabs hear that ada is still signed in (a realtime event
  // refetched who is signed in before /logout answered).
  other.signedInAgain('ada', Date.now() + 1);
  signedInAgain('ada', Date.now() + 1);
  expect(isForgotten('ada')).toBe(true);
  await expect(engineOf('ada').status()).rejects.toThrow('this device was forgotten');
  await expect(other.engineOf('ada').status()).rejects.toThrow('this device was forgotten');
  expect(workers.length).toBe(started);

  // Signed out, both databases go again and stay gone in both tabs.
  steps.length = 0;
  await forgetAccount(queryClient, true);
  await vi.waitFor(() => {
    expect(steps).toEqual(deletes);
  });
  expect(isForgotten('ada')).toBe(true);
  await expect(other.engineOf('ada').status()).rejects.toThrow('this device was forgotten');
  expect(workers.length).toBe(started);
  other.forgetEngines();
});

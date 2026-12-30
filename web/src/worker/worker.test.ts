// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cacheName, updateMessage } from './rules';

// worker.ts runs in the worker's scope: the test hands it one that keeps
// its listeners, and the caches, then plays the browser's events.

type Listener = (event: {
  waitUntil(p: Promise<unknown>): void;
  data?: unknown;
  request?: Request;
  respondWith?: (response: Promise<Response>) => void;
}) => void;

const listeners = new Map<string, Listener>();
const scope = {
  location: { origin: 'https://aiyori.test' },
  registration: {
    showNotification: vi.fn(() => Promise.resolve()),
    getNotifications: vi.fn(() => Promise.resolve([] as { data: unknown; close(): void }[])),
  },
  clients: { claim: vi.fn(() => Promise.resolve()), matchAll: vi.fn(), openWindow: vi.fn() },
  skipWaiting: vi.fn(() => Promise.resolve()),
  addEventListener: (type: string, listener: Listener) => {
    listeners.set(type, listener);
  },
};
const opened = { addAll: vi.fn(() => Promise.resolve()) };
const store = {
  has: vi.fn(() => Promise.resolve(false)),
  open: vi.fn(() => Promise.resolve(opened)),
  // In the order they were made, as caches.keys() lists them.
  keys: vi.fn(() => Promise.resolve([cacheName('v0'), cacheName('v1'), cacheName('v2')])),
  delete: vi.fn(() => Promise.resolve(true)),
  match: vi.fn((_: Request, options: { cacheName?: string }) =>
    Promise.resolve(options.cacheName === undefined ? new Response('old build') : undefined),
  ),
};

/** What the build writes in and the scope gives; the test setup takes
 * the stubs away after each test. */
function workerGlobals() {
  vi.stubGlobal('caches', store);
  vi.stubGlobal('__APP_SHELL__', [
    'https://aiyori.test/index.html',
    'https://aiyori.test/assets/app.js',
  ]);
  vi.stubGlobal('__APP_VERSION__', 'v2');
}

beforeAll(async () => {
  workerGlobals();
  vi.stubGlobal('self', scope);
  await import('./worker');
  vi.unstubAllGlobals();
});

beforeEach(() => {
  vi.clearAllMocks();
  workerGlobals();
});

/** Plays one event and waits for what it extended its life with. */
async function play(type: string, data?: unknown) {
  const waits: Promise<unknown>[] = [];
  listeners.get(type)?.({ waitUntil: (p) => waits.push(p), data });
  await Promise.all(waits);
}

test('a new version takes over as soon as it has its files, without waiting to be asked', async () => {
  let cached = false;
  opened.addAll.mockImplementationOnce(() => {
    cached = true;
    return Promise.resolve();
  });
  scope.skipWaiting.mockImplementationOnce(() => {
    expect(cached, 'the files are cached before it takes over').toBe(true);
    return Promise.resolve();
  });
  await play('install');
  expect(store.open).toHaveBeenCalledWith(cacheName('v2'));
  expect(scope.skipWaiting).toHaveBeenCalledOnce();
});

test('a version whose files could not be cached does not take over, and leaves no cache', async () => {
  opened.addAll.mockImplementationOnce(() => Promise.reject(new Error('offline')));
  await expect(play('install')).rejects.toThrow('offline');
  expect(scope.skipWaiting).not.toHaveBeenCalled();
  // An empty cache would count as the release before the next one.
  expect(store.delete.mock.calls).toEqual([[cacheName('v2')]]);
});

test('a failed fill keeps a cache of the version that was there before it', async () => {
  store.has.mockImplementationOnce(() => Promise.resolve(true));
  opened.addAll.mockImplementationOnce(() => Promise.reject(new Error('offline')));
  await expect(play('install')).rejects.toThrow('offline');
  expect(store.delete).not.toHaveBeenCalled();
});

test('once active it controls the open pages and keeps the previous release cache', async () => {
  await play('activate');
  expect(store.delete.mock.calls).toEqual([[cacheName('v0')]]);
  expect(scope.clients.claim).toHaveBeenCalledOnce();
});

test('a page of an older build still asks it to take over', async () => {
  await play('message', { type: updateMessage });
  expect(scope.skipWaiting).toHaveBeenCalledOnce();
  await play('message', { type: 'other' });
  expect(scope.skipWaiting).toHaveBeenCalledOnce();
});

test('after a takeover, a file of the previous build still comes from its cache', async () => {
  let answer: Promise<Response> | undefined;
  listeners.get('fetch')?.({
    waitUntil: () => undefined,
    request: new Request('https://aiyori.test/assets/sealing-old.js'),
    respondWith: (response) => {
      answer = response;
    },
  });
  expect(await (await answer)?.text()).toBe('old build');
  expect(store.match).toHaveBeenCalledTimes(2);
});

test('a push brings the number for the icon, none takes it away, and one without leaves it', async () => {
  const app = {
    setAppBadge: vi.fn(() => Promise.resolve()),
    clearAppBadge: vi.fn(() => Promise.reject(new Error('not allowed'))),
  };
  vi.stubGlobal('navigator', app);
  const push = (data: object) => play('push', { json: () => data });
  await push({ title: 'Ben', open: 3 });
  expect(app.setAppBadge).toHaveBeenCalledExactlyOnceWith(3);
  await push({ title: 'Ben' });
  await push({ title: 'Ben', open: '4' });
  expect(app.setAppBadge).toHaveBeenCalledOnce();
  expect(app.clearAppBadge).not.toHaveBeenCalled();
  await push({ read: ['a'], open: 0 });
  expect(app.clearAppBadge).toHaveBeenCalledOnce();
  vi.stubGlobal('navigator', {});
  await push({ title: 'Ben', open: 3 });
  expect(scope.registration.showNotification).toHaveBeenCalledTimes(4);
});

test('a push shows its alert and closes the read ones; one that only closes shows nothing', async () => {
  const close = vi.fn();
  scope.registration.getNotifications.mockResolvedValue([{ data: { id: 'a' }, close }]);
  const push = (data: object) => play('push', { json: () => data });
  await push({ title: 'Ben', url: '/messages/b', read: ['a'] });
  expect(scope.registration.showNotification).toHaveBeenCalledOnce();
  expect(close).toHaveBeenCalledOnce();
  await push({ read: ['a'] });
  expect(scope.registration.showNotification).toHaveBeenCalledOnce();
  expect(close).toHaveBeenCalledTimes(2);
});

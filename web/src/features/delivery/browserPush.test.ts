// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { notifyState } from '../notify/mocks/notifyState';
import { receivesPush, renewStored } from './delivery';
import { moveOffPushScope } from './browserPush';

// The app worker runs in a build only; these tests stand in for one, with
// a browser that has push.
function asBuild() {
  vi.stubEnv('PROD', true);
  vi.stubGlobal('PushManager', vi.fn());
  Object.defineProperty(navigator, 'serviceWorker', { configurable: true, value: fakeContainer() });
}

function fakeContainer() {
  return {
    controller: null,
    register: vi.fn(() => Promise.resolve(fakeRegistration('/'))),
    ready: Promise.resolve(fakeRegistration('/')),
    getRegistrations: vi.fn(() => Promise.resolve([] as unknown[])),
    addEventListener: vi.fn(),
  };
}

function fakeRegistration(scope: string, subscribed = false) {
  const sub = {
    endpoint: `https://push.example.org${scope}`,
    toJSON: () => ({ keys: { p256dh: 'p', auth: 'a' } }),
  };
  return {
    scope: `https://aiyori.test${scope}`,
    waiting: null,
    addEventListener: vi.fn(),
    update: vi.fn(() => Promise.resolve()),
    unregister: vi.fn(() => Promise.resolve(true)),
    pushManager: {
      getSubscription: vi.fn(() => Promise.resolve(subscribed ? sub : null)),
      subscribe: vi.fn(() => Promise.resolve(sub)),
    },
  };
}

afterEach(() => {
  Reflect.deleteProperty(navigator, 'serviceWorker');
});

function server(fails?: 'save' | 'remove') {
  const step = (name: string) =>
    vi.fn(() => (fails === name ? Promise.reject(new Error(name)) : Promise.resolve()));
  return {
    publicKey: vi.fn(() => Promise.resolve('AAAA')),
    save: step('save'),
    remove: step('remove'),
  };
}

function withOld(subscribed = true) {
  asBuild();
  vi.stubGlobal('Notification', { permission: 'granted', requestPermission: () => 'granted' });
  const old = fakeRegistration('/push/', subscribed);
  const container = navigator.serviceWorker as unknown as ReturnType<typeof fakeContainer>;
  container.getRegistrations.mockResolvedValue([old]);
  return old;
}

test('the old /push/ subscription moves: subscribe, store, delete the old, then unregister', async () => {
  const old = withOld();
  const steps = server();
  const moved = await moveOffPushScope(steps);
  expect(moved).toEqual({ endpoint: 'https://push.example.org/', p256dh: 'p', auth: 'a' });
  expect(steps.save).toHaveBeenCalledWith(moved);
  expect(steps.remove).toHaveBeenCalledWith('https://push.example.org/push/');
  expect(old.unregister).toHaveBeenCalled();
  const order = [steps.save, steps.remove, old.unregister].map(
    (m) => m.mock.invocationCallOrder[0] ?? 0,
  );
  expect(order).toEqual([...order].sort((x, y) => x - y));
});

test('a step that fails leaves the old worker working', async () => {
  for (const fails of ['save', 'remove'] as const) {
    const old = withOld();
    await expect(moveOffPushScope(server(fails))).rejects.toThrow(fails);
    expect(old.unregister).not.toHaveBeenCalled();
  }
});

test('an old worker without a subscription goes; without one nothing happens', async () => {
  const steps = server();
  asBuild();
  await expect(moveOffPushScope(steps)).resolves.toBeNull();
  const old = withOld(false);
  await expect(moveOffPushScope(steps)).resolves.toBeNull();
  expect(old.unregister).toHaveBeenCalled();
  expect(steps.save).not.toHaveBeenCalled();
});

test('a browser receives push only while push is on and the server stores its endpoint', () => {
  const mine = 'https://push.example.org/mine';
  expect(receivesPush(true, mine, [{ endpoint: mine }])).toBe(true);
  // The server deleted it (gone at the push service, removed elsewhere);
  // the browser still has it.
  expect(receivesPush(true, mine, [{ endpoint: 'https://push.example.org/other' }])).toBe(false);
  expect(receivesPush(true, mine, undefined)).toBe(false);
  expect(receivesPush(true, undefined, [{ endpoint: mine }])).toBe(false);
  expect(receivesPush(false, mine, [{ endpoint: mine }])).toBe(false);
});

test('a start renews a stored browser and does not bring back one the server dropped', async () => {
  const sub = { endpoint: 'https://push.example.org/mine', p256dh: 'p', auth: 'a' };
  expect(await renewStored(sub)).toBe(false);
  expect(notifyState.subscriptions).toEqual([]);
  const at = '2026-01-01T00:00:00Z';
  notifyState.subscriptions.push({
    id: 's1',
    endpoint: sub.endpoint,
    createdAt: at,
    renewedAt: at,
  });
  expect(await renewStored(sub)).toBe(true);
  expect(notifyState.subscriptions[0]?.renewedAt).not.toBe(at);
});

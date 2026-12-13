// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderChat } from '../../chat/testing';
import { notifyState } from '../../notify/mocks/notifyState';
import { hintDismissed } from '../hints/hintDismissal';
import { PushPrompt } from './PushPrompt';

// A build's browser that can take push and has no subscription until the
// person turns it on (as push.test.ts stands in for one).
const endpoint = 'https://push.example.org/new';
let subscribed = false;

function registration() {
  const sub = { endpoint, toJSON: () => ({ keys: { p256dh: 'p', auth: 'a' } }) };
  return {
    scope: 'https://aiyori.test/',
    waiting: null,
    addEventListener: vi.fn(),
    update: vi.fn(() => Promise.resolve()),
    pushManager: {
      getSubscription: vi.fn(() => Promise.resolve(subscribed ? sub : null)),
      subscribe: vi.fn(() => {
        subscribed = true;
        return Promise.resolve(sub);
      }),
    },
  };
}

beforeEach(() => {
  subscribed = false;
  notifyState.subscriptions = [];
  vi.stubEnv('PROD', true);
  vi.stubGlobal('PushManager', vi.fn());
  vi.stubGlobal('Notification', {
    permission: 'default',
    requestPermission: () => Promise.resolve('granted'),
  });
  Object.defineProperty(navigator, 'serviceWorker', {
    configurable: true,
    value: {
      controller: null,
      register: vi.fn(() => Promise.resolve(registration())),
      ready: Promise.resolve(registration()),
      getRegistrations: vi.fn(() => Promise.resolve([])),
      addEventListener: vi.fn(),
    },
  });
});

afterEach(() => {
  Reflect.deleteProperty(navigator, 'serviceWorker');
});

// The frame's main, where focus goes when the notice does.
function InMain() {
  return (
    <main tabIndex={-1}>
      <PushPrompt />
    </main>
  );
}

function renderPrompt() {
  renderChat('/prompt', [{ path: '/prompt', component: InMain }]);
}

test('a new device offers push; the tap subscribes it and turns push on', async () => {
  notifyState.settings.push = false;
  renderPrompt();
  const prompt = await screen.findByRole('region', {
    name: 'Get notifications on this device',
  });
  await userEvent.click(within(prompt).getByRole('button', { name: 'Turn on' }));
  await waitFor(() => {
    expect(notifyState.settings.push).toBe(true);
  });
  expect(notifyState.subscriptions.map((s) => s.endpoint)).toEqual([endpoint]);
  await waitFor(() => {
    expect(screen.queryByRole('region', { name: /this device/ })).toBeNull();
  });
  expect(screen.getByRole('main')).toHaveFocus();
  expect(hintDismissed('push')).toBe(false);
});

test('"Not now" holds on this device; a person who set push off elsewhere is not asked', async () => {
  notifyState.settings.push = true;
  renderPrompt();
  const prompt = await screen.findByRole('region', {
    name: 'Get notifications on this device',
  });
  await userEvent.click(within(prompt).getByRole('button', { name: 'Not now' }));
  expect(screen.queryByRole('region', { name: /this device/ })).toBeNull();
  expect(screen.getByRole('main')).toHaveFocus();
  expect(hintDismissed('push')).toBe(true);
  expect(hintDismissed('push', Date.now() + 15 * 24 * 60 * 60_000)).toBe(false);
});

test('"Don’t show again" holds for good', async () => {
  renderPrompt();
  const prompt = await screen.findByRole('region', {
    name: 'Get notifications on this device',
  });
  await userEvent.click(within(prompt).getByRole('button', { name: 'Don’t show again' }));
  expect(screen.getByRole('main')).toHaveFocus();
  expect(hintDismissed('push', Date.now() + 365 * 24 * 60 * 60_000)).toBe(true);
});

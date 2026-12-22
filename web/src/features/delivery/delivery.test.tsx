// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockAccounts, resetIdentityMock } from '../identity/mocks/identity';
import { notifyState } from '../notify/mocks/notifyState';
import { SignedInTopics } from '../../realtime/useTopic';
import { chatPages, renderChat } from '../chat/testing';
import { SettingsPage } from '../notify/preferences/SettingsPage';

// Web push and the email digest on the settings page, on the mocks; the
// test browser (jsdom) has no service worker, so it cannot subscribe.

function renderSettings(path = '/settings/notifications') {
  resetIdentityMock(true);
  const ada = mockAccounts()[0];
  if (!ada) throw new Error('no mock account');
  return renderChat(
    path,
    [...chatPages, { path: '/settings/notifications', component: SettingsPage }],
    () => (
      <>
        <SignedInTopics me={ada.id} />
        <Outlet />
      </>
    ),
  );
}

test('push is turned on and off, and a browser is opened and removed', async () => {
  notifyState.subscriptions = [
    {
      id: 's1',
      endpoint: 'https://push.example.org/abc',
      createdAt: '2026-11-01T08:00:00Z',
      renewedAt: '2026-11-20T08:00:00Z',
    },
  ];
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Push notifications' });
  expect(
    await within(panel).findByText('This browser cannot receive push notifications.'),
  ).toBeVisible();
  const toggle = within(panel).getByRole('switch', { name: /Push to my browsers/ });
  await userEvent.click(toggle);
  await waitFor(() => {
    expect(notifyState.settings.push).toBe(true);
  });
  await waitFor(() => {
    expect(toggle).toBeChecked();
  });
  await userEvent.click(within(panel).getByRole('button', { name: /^push\.example\.org/ }));
  const dialog = await screen.findByRole('dialog', { name: 'push.example.org' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Remove push.example.org' }));
  const confirm = await screen.findByRole('dialog', { name: 'Remove push.example.org' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Remove' }));
  expect(await within(panel).findByText('No browser receives push yet.')).toBeVisible();
  await userEvent.click(toggle);
  await waitFor(() => {
    expect(notifyState.settings.push).toBe(false);
  });
});

test('the digest asks to confirm the address, then is confirmed from the mail link', async () => {
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Email digest' });
  await userEvent.click(within(panel).getByRole('switch', { name: /daily digest/ }));
  expect(await within(panel).findByRole('status')).toHaveTextContent('We sent a link');
  await userEvent.selectOptions(within(panel).getByLabelText('Send at'), '18');
  await waitFor(() => {
    expect(notifyState.settings.digest.hour).toBe(18);
  });
  const token = notifyState.digestToken;
  if (!token) throw new Error('no confirmation token');
  cleanup();

  window.history.replaceState(null, '', `/settings/notifications#digest=${token}`);
  renderSettings(`/settings/notifications#digest=${token}`);
  const again = await screen.findByRole('region', { name: 'Email digest' });
  expect(await within(again).findByText(/Your address is confirmed/)).toBeVisible();
  expect(window.location.hash).toBe('');
});

test('unread mentions and direct messages can be mailed without the daily digest', async () => {
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Email digest' });
  await userEvent.selectOptions(
    within(panel).getByLabelText('Email me about unread mentions and direct messages'),
    'fifteenMinutes',
  );
  expect(await within(panel).findByRole('status')).toHaveTextContent('We sent a link');
  expect(notifyState.settings.digest).toMatchObject({ enabled: false, missed: 'fifteenMinutes' });
  await userEvent.selectOptions(
    within(panel).getByLabelText('Email me about unread mentions and direct messages'),
    'off',
  );
  await waitFor(() => {
    expect(notifyState.settings.digest.missed).toBeUndefined();
  });
});

test('the digest says since when the mail server refuses the address', async () => {
  notifyState.settings.digest = {
    enabled: true,
    hour: 8,
    confirmed: true,
    refusedAt: '2026-11-20T08:00:00Z',
  };
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Email digest' });
  expect(await within(panel).findByRole('status')).toHaveTextContent(
    'The mail server refused your address on 11/20/2026',
  );
});

const hintName = 'Get Aiyori on your Home Screen';

/** An iPhone's Safari, opened from the Home Screen or not. */
function asIphoneSafari(standalone: boolean) {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue(
    'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1',
  );
  Object.defineProperty(navigator, 'standalone', { configurable: true, value: standalone });
}

afterEach(() => {
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, 'standalone');
});

test('in Safari on an iPhone the push settings show the Home Screen hint, without its dismissal', async () => {
  asIphoneSafari(false);
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Push notifications' });
  const hint = await within(panel).findByRole('region', { name: hintName });
  expect(within(hint).queryByRole('button')).toBeNull();
  expect(within(panel).queryByText('This browser cannot receive push notifications.')).toBeNull();
});

test('the installed app and other platforms show no hint', async () => {
  asIphoneSafari(true);
  renderSettings();
  const installed = await screen.findByRole('region', { name: 'Push notifications' });
  await within(installed).findByRole('switch', { name: /Push to my browsers/ });
  expect(within(installed).queryByRole('region', { name: hintName })).toBeNull();
  cleanup();
  vi.restoreAllMocks();
  Reflect.deleteProperty(navigator, 'standalone');
  renderSettings();
  const desk = await screen.findByRole('region', { name: 'Push notifications' });
  await within(desk).findByRole('switch', { name: /Push to my browsers/ });
  expect(within(desk).queryByRole('region', { name: hintName })).toBeNull();
});

test('a test push over the limit says how many were sent and when to try again', async () => {
  notifyState.subscriptions = [
    {
      id: 's1',
      endpoint: 'https://push.example.org/abc',
      createdAt: '2026-11-01T08:00:00Z',
      renewedAt: '2026-11-20T08:00:00Z',
    },
  ];
  notifyState.testPushes = Array.from({ length: 5 }, () => Date.now());
  renderSettings();
  const panel = await screen.findByRole('region', { name: 'Push notifications' });
  await userEvent.click(
    await within(panel).findByRole('button', { name: 'Send test notification' }),
  );
  expect(
    await within(panel).findByText(
      'You sent 5 test notifications in the last minute. Try again in a minute.',
    ),
  ).toBeVisible();
});

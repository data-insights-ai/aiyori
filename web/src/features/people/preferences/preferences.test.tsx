// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTheme } from '@data-insights-ai/ui';
import { Outlet } from '@tanstack/react-router';
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { useTranslation } from 'react-i18next';

import { createQueryClient } from '../../../app/queryClient';
import { setLanguage } from '../../../i18n/i18n';
import {
  failingPreferenceChanges,
  mockPreferencesFromAnotherDevice,
  resetPreferencesMock,
} from '../mocks/preferences';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { SignedInTopics } from '../../../realtime/useTopic';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { general, renderChat } from '../../chat/testing';
import { AppliedPreferences } from './AppliedPreferences';
import { SettingsPage } from './SettingsPage';

function renderSettings() {
  renderChat('/settings/preferences', [{ path: '/settings/preferences', component: SettingsPage }]);
}

function renderChannel() {
  renderChat(`/channels/${general}`);
  return screen.findByLabelText('Message #general');
}

test('the preferences section has a panel per kind of preference', async () => {
  renderSettings();
  expect(await screen.findByRole('heading', { name: 'Appearance', level: 3 })).toBeInTheDocument();
  for (const name of ['Language and time', 'Writing messages', 'Sidebar and conversations'])
    expect(screen.getByRole('heading', { name, level: 3 })).toBeInTheDocument();
});

test('a theme and a density apply at once and are saved', async () => {
  renderSettings();
  const theme = await screen.findByRole('group', { name: 'Theme' });
  await waitFor(() => {
    expect(within(theme).getByRole('radio', { name: 'Auto' })).toBeChecked();
  });
  await userEvent.click(within(theme).getByRole('radio', { name: 'Dark' }));
  expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
  await userEvent.click(screen.getByRole('radio', { name: 'Compact' }));
  expect(document.documentElement).toHaveAttribute('data-density', 'compact');

  // Another device, or an agent with an API key, reads the same.
  const saved = (await (await fetch('/api/v1/me/preferences')).json()) as Record<string, string>;
  expect(saved).toMatchObject({ theme: 'dark', density: 'compact' });
});

test('a change on another device reaches this one live', async () => {
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  renderChat(
    '/settings/preferences',
    [{ path: '/settings/preferences', component: SettingsPage }],
    () => (
      <>
        <SignedInTopics me={ada.id} />
        <Outlet />
      </>
    ),
  );
  const theme = await screen.findByRole('group', { name: 'Theme' });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`user:${ada.id}`);
  });
  mockPreferencesFromAnotherDevice({ theme: 'dark', language: 'de' });
  await waitFor(() => {
    expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
  });
  expect(within(theme).getByRole('radio', { name: 'Dunkel' })).toBeChecked();
  expect(document.documentElement).toHaveAttribute('lang', 'de');
});

test('the language overrides the browser', async () => {
  renderSettings();
  await userEvent.selectOptions(await screen.findByLabelText('Language'), 'de');
  expect(await screen.findByRole('heading', { name: 'Darstellung', level: 3 })).toBeVisible();
  expect(document.documentElement).toHaveAttribute('lang', 'de');
  await userEvent.selectOptions(screen.getByLabelText('Sprache'), 'auto');
  expect(await screen.findByRole('heading', { name: 'Appearance', level: 3 })).toBeVisible();
});

test('with Ctrl+Enter to send, Enter adds a line', async () => {
  resetPreferencesMock({ sendKey: 'modEnter' });
  const composer = await renderChannel();
  await userEvent.type(composer, 'one{Enter}two');
  expect(composer.textContent).toBe('onetwo');
  await waitFor(() => {
    // The send button's tooltip says the key.
    expect(screen.getByRole('button', { name: 'Send' })).toHaveAttribute(
      'title',
      expect.stringMatching(/Ctrl\+Enter/),
    );
  });
  await userEvent.type(composer, '{Control>}{Enter}{/Control}');
  await waitFor(() => {
    expect(composer.textContent).toBe('');
  });
  // Enter started a line: the message shows two.
  const text = await screen.findByText(
    (_, element) => element?.getAttribute('role') === 'paragraph' && /^one/.test(element.innerHTML),
  );
  expect(text.innerHTML).toBe('one<br>\ntwo');
});

test('times follow the chosen clock', async () => {
  resetPreferencesMock({ timeFormat: 'h12' });
  await renderChannel();
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  await waitFor(() => {
    expect(within(feed).getAllByRole('article')[0]).toHaveAccessibleName(/[AP]M$/);
  });
});

test('the first render is already in the person’s theme and language', async () => {
  resetPreferencesMock({ theme: 'dark', language: 'de' });
  const first: { theme: string; title: string }[] = [];
  function Probe() {
    const { t } = useTranslation();
    const theme = useTheme().choice;
    if (first.length === 0) first.push({ theme, title: t('sections.settings.preferences') });
    return <p>{t('sections.settings.preferences')}</p>;
  }
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AppliedPreferences>
        <Probe />
      </AppliedPreferences>
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Präferenzen')).toBeInTheDocument();
  expect(first).toEqual([{ theme: 'dark', title: 'Präferenzen' }]);
  expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
  await setLanguage('en');
});

test('a preferences request that hangs shows the defaults soon, not a blank page', async () => {
  // It answers, as the mock does, only once the page is up: every test
  // ends its requests.
  let answer: () => void = () => undefined;
  const up = new Promise<void>((resolve) => {
    answer = resolve;
  });
  server.use(
    http.get('/me/preferences', async () => {
      await up;
    }),
  );
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AppliedPreferences hold={20}>
        <p>Shown</p>
      </AppliedPreferences>
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Shown')).toBeInTheDocument();
  answer();
});

test('a choice the server refuses is undone and explained', async () => {
  server.use(failingPreferenceChanges());
  renderSettings();
  const theme = await screen.findByRole('group', { name: 'Theme' });
  await userEvent.click(within(theme).getByRole('radio', { name: 'Dark' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
  expect(within(theme).getByRole('radio', { name: 'Auto' })).toBeChecked();
});

test('the preferences mock refuses what the server refuses', async () => {
  const response = await fetch('/api/v1/me/preferences', {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ theme: 'blue' }),
  });
  expect(response.status).toBe(422);
});

test('the sidebar and conversation switches are saved as they change', async () => {
  renderSettings();
  const previews = await screen.findByRole('switch', { name: /Show link previews/ });
  await waitFor(() => {
    expect(previews).toBeChecked();
  });
  await userEvent.click(previews);
  await userEvent.click(screen.getByRole('switch', { name: /Group unread conversations/ }));
  await userEvent.click(screen.getByRole('switch', { name: /Previews of my new links/ }));
  await waitFor(async () => {
    const saved = (await (await fetch('/api/v1/me/preferences')).json()) as Record<string, unknown>;
    expect(saved).toMatchObject({
      linkPreviews: false,
      unreadSection: true,
      joinLeave: true,
      previewMyLinks: false,
    });
  });
});

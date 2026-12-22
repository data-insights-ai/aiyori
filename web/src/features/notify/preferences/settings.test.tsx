// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { renderChat } from '../../chat/testing';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { notifyState } from '../mocks/notifyState';
import { SettingsPage } from './SettingsPage';

function renderSettings() {
  resetIdentityMock(true);
  return renderChat('/settings/notifications', [
    { path: '/settings/notifications', component: SettingsPage },
  ]);
}

test('settings that cannot be read say so, and Try again reads them', async () => {
  server.use(
    http.get('/me/notification-settings', ({ response }) =>
      response('default').json(problem(500), { status: 500 }),
    ),
  );
  renderSettings();
  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
  expect(screen.queryByText('Loading…')).toBeNull();
  server.resetHandlers();
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByRole('heading', { name: 'What notifies you' })).toBeInTheDocument();
});

const days = [
  { day: 'monday' as const, start: '09:00', end: '17:00' },
  { day: 'tuesday' as const, start: '09:00', end: '17:00' },
  { day: 'friday' as const, start: '08:00', end: '12:30' },
];

test('hours that differ by day are shown', async () => {
  notifyState.settings.schedule = { enabled: true, days };
  renderSettings();
  expect(await screen.findByText('Monday and Tuesday · 09:00–17:00')).toBeInTheDocument();
  expect(screen.getByText('Friday · 08:00–12:30')).toBeInTheDocument();
});

test('hours that differ by day stay when something else is saved', async () => {
  notifyState.settings.schedule = { enabled: true, days };
  renderSettings();
  const edit = (await screen.findByRole('heading', { name: 'What notifies you' })).closest(
    'section',
  );
  await userEvent.click(
    [...(edit?.querySelectorAll('button') ?? [])].find((b) => b.textContent === 'Edit') as Element,
  );
  await userEvent.clear(screen.getByLabelText('Keywords'));
  await userEvent.type(screen.getByLabelText('Keywords'), 'launch');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(notifyState.settings.keywords).toEqual(['launch']);
  });
  expect(notifyState.settings.schedule.days).toEqual(days);
});

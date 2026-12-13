// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockAccounts } from '../../identity/mocks/identity';
import { DirectRoute } from './DirectRoute';
import { chatPages, renderChat } from '../testing';

test('the notes to self open as a direct conversation named "(you)"', async () => {
  const ada = mockAccounts()[0]?.id ?? '';
  renderChat(`/direct/${ada}`, [...chatPages, { path: '/direct/$userId', component: DirectRoute }]);
  expect(await screen.findByRole('heading', { name: 'Ada Admin (you)' })).toBeInTheDocument();
  const composer = await screen.findByLabelText('Message Ada Admin (you)');
  await userEvent.type(composer, 'buy milk{Enter}');
  const feed = within(await screen.findByRole('feed', { name: 'Messages' }));
  expect(await feed.findByText('buy milk')).toBeInTheDocument();
});

test('a direct conversation begins as a conversation with the person', async () => {
  const bob = mockAccounts()[1]?.id ?? '';
  renderChat(`/direct/${bob}`, [...chatPages, { path: '/direct/$userId', component: DirectRoute }]);
  expect(
    await screen.findByText('This is the beginning of your conversation with Bob.'),
  ).toBeInTheDocument();
});

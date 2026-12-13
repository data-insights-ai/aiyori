// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen } from '@testing-library/react';
import { Outlet } from '@tanstack/react-router';

import { mockAccounts } from '../../identity/mocks/identity';
import { resetPreferencesMock } from '../../people/mocks/preferences';
import { SignedInTopics } from '../../../realtime/useTopic';
import { me } from '../mocks/chatState';
import { chatPages, general, renderChat } from '../testing';

/** The chat with Ada's realtime topics, where the channel's changes are heard. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

/** Ada sets #general's topic and removes Bob, through the API. */
async function changeGeneral() {
  const bob = mockAccounts()[1]?.id ?? '';
  await act(async () => {
    await fetch(`/api/v1/channels/${general}`, {
      method: 'PATCH',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ topic: 'Ship it' }),
    });
    await fetch(`/api/v1/channels/${general}/members/${bob}`, { method: 'DELETE' });
  });
}

test('a channel shows its changes as lines, live', async () => {
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  await screen.findByRole('feed');
  await changeGeneral();
  expect(await screen.findByText('Ada Admin set the topic to “Ship it”.')).toBeInTheDocument();
  expect(await screen.findByText('Ada Admin removed Bob from the channel.')).toBeInTheDocument();
  expect(
    // Its name says when too, as the line shows.
    screen.getByRole('article', { name: /^Ada Admin removed Bob from the channel\. At \d\d:\d\d/ }),
  ).toBeInTheDocument();
});

test('join and leave lines stay hidden for one who turned them off', async () => {
  resetPreferencesMock({ joinLeave: false });
  renderChat(`/channels/${general}`, chatPages, WithTopics);
  await screen.findByRole('feed');
  await changeGeneral();
  expect(await screen.findByText('Ada Admin set the topic to “Ship it”.')).toBeInTheDocument();
  expect(screen.queryByText('Ada Admin removed Bob from the channel.')).not.toBeInTheDocument();
});

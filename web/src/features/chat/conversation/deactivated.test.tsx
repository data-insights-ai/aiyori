// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen } from '@testing-library/react';

import { mockAccounts, mockSetDisabled } from '../../identity/mocks/identity';
import { Outlet } from '@tanstack/react-router';

import { SignedInTopics } from '../../../realtime/useTopic';
import { me, state } from '../mocks/chatState';
import { chatPages, renderChat } from '../testing';

/** The chat with Ada's realtime topics, where enabling an account is heard. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

/** The seeded direct conversation of Ada and Bob. */
function withBob() {
  const bob = mockAccounts()[1]?.id ?? '';
  const dm = state.channels.find(
    (c) => c.kind === 'direct' && c.directMembers?.length === 2 && c.directMembers.includes(bob),
  );
  return { bob, dm: dm?.id ?? '' };
}

test('a direct conversation with a deactivated person is read-only until they are back', async () => {
  const { bob, dm } = withBob();
  renderChat(`/channels/${dm}`, chatPages, WithTopics);
  expect(await screen.findByRole('textbox', { name: /^Message/ })).toBeInTheDocument();
  act(() => {
    mockSetDisabled(bob, true);
  });
  expect(
    await screen.findByText('Bob is deactivated. You can read this conversation but not reply.'),
  ).toBeInTheDocument();
  expect(screen.getAllByText('Deactivated').length).toBeGreaterThan(0);
  expect(screen.queryByRole('textbox', { name: /^Message/ })).not.toBeInTheDocument();
  act(() => {
    mockSetDisabled(bob, false);
  });
  expect(await screen.findByRole('textbox', { name: /^Message/ })).toBeInTheDocument();
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { me, state } from '../chat/mocks/chatState';
import { channelDetailsPage, chatPages, general, renderChat } from '../chat/testing';
import { setShareDeliveries } from './mocks/shares';

// Shared channels and link previews on the mocks, signed in as Ada, an
// admin who owns #general.

const pages = [...chatPages, channelDetailsPage];

async function openSettings() {
  renderChat(`/channels/${general}/details`, pages);
  // Sharing is part of the details' first tab, About.
  await screen.findByRole('region', { name: 'Shared with another organization' });
}

test('an admin invites another organization in a side dialog and withdraws the invitation', async () => {
  await openSettings();
  await userEvent.click(await screen.findByRole('button', { name: 'Invite an organization' }));
  const dialog = await screen.findByRole('dialog', { name: 'Invite another organization' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Invite an organization' }));
  expect(await within(dialog).findByText(/^omshare_/)).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }));
  expect(await screen.findByText(/^Waiting for the other organization/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Withdraw the invitation' }));
  const confirm = await screen.findByRole('dialog', { name: 'Withdraw the invitation' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Withdraw the invitation' }));
  expect(await screen.findByRole('button', { name: 'Invite an organization' })).toBeInTheDocument();
});

async function join() {
  await openSettings();
  await userEvent.click(await screen.findByRole('button', { name: 'Join a shared channel' }));
  const dialog = await screen.findByRole('dialog', { name: 'Join a shared channel' });
  await userEvent.type(
    within(dialog).getByRole('textbox', { name: /Address/ }),
    'https://chat.partner.example',
  );
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Code' }), 'omshare_abc');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Join a shared channel' }));
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
}

test('an admin joins a shared channel, which its header then names', async () => {
  await join();
  expect(await screen.findByText(/^Shared with Partner Org \(/)).toBeInTheDocument();
});

test('a share shows in one notice what failed and what waits for the other organization to update', async () => {
  await join();
  act(() => {
    setShareDeliveries(general, { failedDeliveries: 1, waitingDeliveries: 2 });
  });
  const waiting = await screen.findByText('2 changes wait until Partner Org updates Aiyori.');
  const notice = waiting.closest('[role="note"]');
  expect(notice).toHaveTextContent('Partner Org did not take 1 message in the last 30 days.');
});

test('a message shows its link previews, which its author removes, and a relayed author', async () => {
  const own = state.messages.find((m) => m.channelId === general && m.authorId === me());
  if (!own) throw new Error('no message of Ada in #general');
  own.previews = [
    {
      position: 0,
      url: 'https://example.org/a',
      title: 'Page A',
      description: 'About A',
      siteName: 'Example',
    },
  ];
  const relayed = state.messages.find((m) => m.channelId === general && m.authorId !== me());
  if (!relayed) throw new Error('no other message in #general');
  relayed.origin = { authorName: 'Grace' };
  renderChat(`/channels/${general}`);
  expect(await screen.findByRole('link', { name: 'Page A' })).toHaveAttribute(
    'href',
    'https://example.org/a',
  );
  expect(screen.getByRole('link', { name: 'Team calendar' })).toBeInTheDocument();
  expect(screen.getAllByText('Grace').length).toBeGreaterThan(0);
  expect(
    screen.queryByRole('button', { name: 'Remove the preview of Team calendar' }),
  ).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Remove the preview of Page A' }));
  await waitFor(() => {
    expect(screen.queryByRole('link', { name: 'Page A' })).not.toBeInTheDocument();
  });
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../mocks/chatState';
import { mockAccounts, mockDeleteAccount } from '../../identity/mocks/identity';
import { chooseChannelAction, renderChat } from '../testing';

const channelNamed = (name: string) => {
  const c = state.channels.find((x) => x.name === name);
  if (!c) throw new Error(`no #${name} in the mock`);
  return c;
};

test('the people picker searches the directory as one types', async () => {
  renderChat('/new');
  const field = await screen.findByRole('combobox', { name: 'Write to' });
  await userEvent.type(field, 'weber');
  await waitFor(() => {
    expect(within(screen.getByRole('listbox')).getAllByRole('option')).toHaveLength(15);
  });
  await userEvent.clear(field);
  await userEvent.type(field, 'dalia.n');
  const only = await screen.findByRole('option', { name: 'Dalia Novak' });
  await userEvent.click(only);
  expect(screen.getByRole('button', { name: 'Remove Dalia Novak' })).toBeInTheDocument();
  await userEvent.type(field, '{Backspace}');
  expect(screen.queryByRole('button', { name: 'Remove Dalia Novak' })).not.toBeInTheDocument();
});

test('a member adds people to a private channel and removes them again', async () => {
  const design = channelNamed('design');
  renderChat(`/channels/${design.id}`);
  await userEvent.click(await screen.findByRole('button', { name: '2 members' }));
  const dialog = await screen.findByRole('dialog', { name: 'Members of #design' });
  // The dialog's title names the members: no card in it names them again.
  expect(within(dialog).queryByRole('heading', { name: 'Members' })).not.toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add people' }));
  const add = await screen.findByRole('dialog', { name: 'Add people' });
  const field = within(add).getByRole('combobox', { name: 'People or groups to add' });
  await userEvent.type(field, 'carla');
  // Carla is in already, so nobody is offered.
  expect(await within(add).findByText('Nobody found')).toBeInTheDocument();
  await userEvent.clear(field);
  await userEvent.type(field, 'bob');
  await userEvent.click(await within(add).findByRole('option', { name: /^Bob(?![’'])/ }));
  await userEvent.click(within(add).getByRole('button', { name: 'Add' }));
  expect(await within(add).findByRole('status')).toHaveTextContent('Added 1 person.');
  await userEvent.click(within(add).getByRole('button', { name: 'Done' }));
  const members = within(dialog).getByRole('list', { name: 'Members' });
  expect(await within(members).findByText('Bob')).toBeInTheDocument();
  expect(state.members.get(design.id)?.size).toBe(3);
});

test('an admin removes a member, the focus going to the next, and a member leaves from the header', async () => {
  const general = channelNamed('general');
  const router = renderChat(`/channels/${general.id}`);
  await userEvent.click(await screen.findByRole('button', { name: '4 members' }));
  const dialog = await screen.findByRole('dialog', { name: 'Members of #general' });
  await userEvent.click(await within(dialog).findByRole('button', { name: 'Actions for Bob' }));
  const actions = await screen.findByRole('menu');
  expect(within(actions).getByRole('menuitem', { name: 'Send a message' })).toHaveAttribute(
    'href',
    expect.stringMatching(/^\/direct\//),
  );
  expect(within(actions).getByRole('menuitem', { name: 'View profile' })).toHaveAttribute(
    'href',
    expect.stringMatching(/^\/people\//),
  );
  await userEvent.click(within(actions).getByRole('menuitem', { name: 'Remove from channel' }));
  await waitFor(() => {
    expect(within(dialog).queryByText('Bob')).not.toBeInTheDocument();
  });
  await waitFor(() => {
    expect(document.activeElement).toHaveAttribute('data-member');
  });
  // Leaving is the conversation's menu's, not the members list's.
  expect(within(dialog).queryByRole('button', { name: 'Leave channel' })).toBeNull();
  await userEvent.keyboard('{Escape}');
  await chooseChannelAction('#general', 'Leave channel');
  const confirm = await screen.findByRole('dialog', { name: 'Leave #general?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Leave channel' }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/channels');
  });
});

test("the picker offers a member their own assistant, never someone else's", async () => {
  const ada = mockAccounts()[0];
  if (!ada) throw new Error('no Ada in the mock');
  renderChat('/new');
  ada.role = 'member';
  try {
    const field = await screen.findByRole('combobox', { name: 'Write to' });
    await userEvent.type(field, 'notes');
    expect(await screen.findByText('Nobody found')).toBeInTheDocument();
    await userEvent.clear(field);
    await userEvent.type(field, 'research');
    expect(await screen.findByRole('option', { name: /^Research Aid/ })).toHaveTextContent(
      'Assistant',
    );
  } finally {
    ada.role = 'admin';
  }
});

test('a deleted account’s messages and membership name a removed account', async () => {
  const general = channelNamed('general');
  const bob = mockAccounts()[1]?.id ?? '';
  expect(state.messages.some((m) => m.channelId === general.id && m.authorId === bob)).toBe(true);
  // renderChat starts the mock signed in afresh, so the deletion comes after.
  renderChat(`/channels/${general.id}`);
  mockDeleteAccount(bob);
  const [author] = await screen.findAllByRole('button', { name: 'Removed account' });
  if (!author) throw new Error('no removed author');
  await userEvent.click(author);
  expect(await screen.findByText(/This account was deleted/)).toBeInTheDocument();
  await userEvent.keyboard('{Escape}');
  await userEvent.click(await screen.findByRole('button', { name: '4 members' }));
  const dialog = await screen.findByRole('dialog', { name: 'Members of #general' });
  const members = within(dialog).getByRole('list', { name: 'Members' });
  expect(await within(members).findByText('Removed account')).toBeInTheDocument();
  expect(within(members).queryByText('Bob')).not.toBeInTheDocument();
});

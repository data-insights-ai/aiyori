// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockGroups } from '../../../../groups/mocks/groups';
import { mockAccounts } from '../../../../identity/mocks/identity';
import { mockPosters } from '../../../mocks/channelSettings';
import { state } from '../../../mocks/chatState';
import { channelDetailsPage, chatPages, general, renderChat } from '../../../testing';

// Announcement channels on the mocks, signed in as Ada, an admin who owns
// #general.

const pages = [...chatPages, channelDetailsPage];
const channel = (id: string) => state.channels.find((c) => c.id === id);

test('an owner makes a channel an announcement channel and manages its posters', async () => {
  const bob = mockAccounts()[1]?.id ?? '';
  renderChat(`/channels/${general}/details`, pages);
  const posting = within(await screen.findByRole('region', { name: 'Posting' }));
  expect(posting.getByText('Every member')).toBeInTheDocument();
  await userEvent.click(posting.getByRole('button', { name: 'Edit' }));
  await userEvent.selectOptions(
    posting.getByRole('combobox', { name: /Who can post/ }),
    'Owners, admins and posters (announcement channel)',
  );
  await userEvent.click(posting.getByRole('checkbox', { name: /Readers can reply in threads/ }));
  await userEvent.click(posting.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(channel(general)).toMatchObject({
      postingMode: 'announcement',
      readerReactions: true,
      readerReplies: false,
    });
  });
  expect(await screen.findByText('No posters yet')).toBeInTheDocument();

  mockPosters(general, [{ kind: 'account', id: bob }]);
  renderChat(`/channels/${general}/details`, pages);
  const remove = await screen.findByRole('button', { name: /^Remove .+ from the posters$/ });
  await userEvent.click(remove);
  expect(await screen.findAllByText('No posters yet')).not.toHaveLength(0);
});

test('a reader sees a note instead of the composer, and no reactions once they are off', async () => {
  const [ada, bob] = mockAccounts();
  const c = channel(general);
  if (!ada || !bob || !c) throw new Error('no seed');
  Object.assign(c, {
    postingMode: 'announcement',
    readerReactions: false,
    readerReplies: true,
    createdBy: bob.id,
  });
  ada.role = 'member';
  try {
    renderChat(`/channels/${general}`);
    expect(
      await screen.findByText('Only posters can write in this channel. You can reply in threads.'),
    ).toBeInTheDocument();
    expect(screen.queryByRole('textbox', { name: 'Message #general' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Add reaction/ })).not.toBeInTheDocument();
  } finally {
    ada.role = 'admin';
  }
});

test('a group poster shows its name and its mark apart', async () => {
  const group = mockGroups()[0];
  if (!group) throw new Error('no group');
  mockPosters(general, [{ kind: 'group', id: group.id }]);
  const c = channel(general);
  if (c) c.postingMode = 'announcement';
  renderChat(`/channels/${general}/details`, pages);
  const name = await screen.findByText(`@${group.handle} – ${group.displayName}`);
  const lead = name.closest('.entry-named');
  expect(lead).not.toBeNull();
  expect(within(lead as HTMLElement).getByText('Group')).toBeInTheDocument();
});

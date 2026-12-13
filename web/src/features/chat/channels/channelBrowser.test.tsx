// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderChat } from '../testing';
import { chooseFilter } from '../../../test/filters';

// The channel browser, as Mattermost's "Browse channels": a row per public
// channel and per private one the reader is in, with its name, purpose,
// members and Join.

const browse = async () => {
  renderChat('/channels');
  const list = await screen.findByRole('list', { name: 'Channels' });
  await within(list).findByRole('link', { name: '#random' });
  return list;
};

const row = (list: HTMLElement, name: string) => {
  const li = within(list).getByRole('link', { name }).closest('li');
  if (!li) throw new Error(`no row ${name}`);
  return li;
};

test('each channel shows its purpose, its members and whether the reader is in it', async () => {
  const list = await browse();
  const random = row(list, '#random');
  // One line under the name: the members, then the purpose.
  expect(within(random).getByRole('link', { name: '#random' })).toHaveAccessibleDescription(
    '2 members · Anything goes',
  );
  expect(within(random).getByRole('button', { name: 'Join #random' })).toBeInTheDocument();
  expect(within(row(list, '#general')).getByText('Joined')).toBeInTheDocument();
});

test("the reader's private channels are listed with a lock, another's never", async () => {
  const list = await browse();
  const design = row(list, '#design');
  // The lock shows it; a screen reader hears it, as the icon is hidden.
  expect(within(design).getByRole('link', { name: '#design' })).toHaveAccessibleDescription(
    /^Private,/,
  );
  expect(
    within(row(list, '#random')).getByRole('link', { name: '#random' }),
  ).not.toHaveAccessibleDescription(/Private/);
  expect(within(list).queryByRole('link', { name: '#leadership' })).toBeNull();
});

test('a search that matches nothing says so', async () => {
  renderChat('/channels');
  await userEvent.type(await screen.findByLabelText('Search channels'), 'zzz');
  expect(await screen.findByText('No channel matches “zzz”.')).toBeInTheDocument();
});

test('the list shows the joined channels or the others, as the server filters them', async () => {
  const list = await browse();
  await chooseFilter('Membership', 'Joined');
  await waitFor(() => {
    expect(within(list).queryByRole('link', { name: '#random' })).toBeNull();
  });
  expect(within(list).getByRole('link', { name: '#general' })).toBeInTheDocument();
  await chooseFilter('Membership', 'Not joined');
  expect(await within(list).findByRole('link', { name: '#random' })).toBeInTheDocument();
  expect(within(list).queryByRole('link', { name: '#general' })).toBeNull();
});

test('the channel type picks the private or the archived ones, which open read-only', async () => {
  const list = await browse();
  await chooseFilter('Channel type', 'Private channels');
  await waitFor(() => {
    expect(within(list).queryByRole('link', { name: '#random' })).toBeNull();
  });
  expect(within(list).getByRole('link', { name: '#design' })).toBeInTheDocument();
  await chooseFilter('Channel type', 'Archived channels');
  const launch = await within(list).findByRole('link', { name: '#launch' });
  expect(within(row(list, '#launch')).getByText('Archived')).toBeInTheDocument();
  expect(within(list).queryByRole('link', { name: '#design' })).toBeNull();
  expect(within(list).queryByRole('link', { name: '#leadership' })).toBeNull();
  await userEvent.click(launch);
  expect(
    await screen.findByText('This channel is archived: it can be read, not written to.'),
  ).toBeInTheDocument();
});

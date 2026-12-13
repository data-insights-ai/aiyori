// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { chooseFilter } from '../../../../test/filters';

import { channelDetailsPage, chatPages, engineering, renderChat } from '../../testing';

// A channel's files, as Slack's and Mattermost's: searched by name on the
// server, sorted, and each opened, shown in its message or downloaded.

test('the files are searched by name, and each opens, shows its message and downloads', async () => {
  renderChat(`/channels/${engineering}/details/files`, [...chatPages, channelDetailsPage]);
  const list = await screen.findByRole('list', { name: 'Files' });
  const name = 'release-checklist-v0.4.pdf';
  const row = (await within(list).findByText(name)).closest('li');
  if (!row) throw new Error('no row');
  expect(within(row).getByRole('button', { name: `View ${name}` })).toHaveAttribute(
    'aria-haspopup',
    'dialog',
  );
  expect(
    within(row).getByRole('link', { name: `Show ${name} in the conversation` }),
  ).toHaveAttribute('href', expect.stringMatching(/^\/messages\//));
  expect(within(row).getByRole('link', { name: `Download ${name}` })).toBeInTheDocument();

  await userEvent.type(screen.getByLabelText('Search files'), 'zzz');
  expect(await screen.findByText('No file matches “zzz”.')).toBeInTheDocument();
  await userEvent.clear(screen.getByLabelText('Search files'));
  await userEvent.type(screen.getByLabelText('Search files'), 'CHECKLIST');
  await waitFor(() => {
    expect(
      within(screen.getByRole('list', { name: 'Files' })).getAllByRole('listitem'),
    ).toHaveLength(1);
  });
  await chooseFilter('Sort files', 'Largest');
  expect(await screen.findByText(name)).toBeInTheDocument();
});

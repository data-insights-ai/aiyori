// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockAccounts } from '../../../identity/mocks/identity';
import { state } from '../../mocks/chatState';
import { channelDetailsPage, chatPages, general, renderChat } from '../../testing';

// A channel's linked groups (docs/explanation/user-groups.md) on the mocks, signed in as Ada, an
// admin who owns #general: @backend's members join through the link and
// leave with it; Bob, added by hand, stays.

test('a linked group brings its members in and takes them out again', async () => {
  const [, bob = '', , devika = ''] = mockAccounts().map((u) => u.id);
  state.members.get(general)?.delete(devika);
  renderChat(`/channels/${general}/details`, [...chatPages, channelDetailsPage]);
  await userEvent.click(await screen.findByRole('link', { name: 'Members' }));
  const linked = within(await screen.findByRole('region', { name: 'Linked groups' }));
  expect(await linked.findByText('No group is linked.')).toBeInTheDocument();
  await userEvent.selectOptions(
    linked.getByRole('combobox', { name: 'Group' }),
    await linked.findByRole('option', { name: '@backend – Backend' }),
  );
  await userEvent.click(linked.getByRole('checkbox', { name: /Default channel of the group/ }));
  await userEvent.click(linked.getByRole('button', { name: 'Link group' }));
  expect(await linked.findByText('Default')).toBeInTheDocument();
  expect(await screen.findByText('through @backend')).toBeInTheDocument();
  expect(state.members.get(general)?.has(devika)).toBe(true);

  await userEvent.click(linked.getByRole('button', { name: 'Unlink Backend' }));
  await waitFor(() => {
    expect(state.members.get(general)?.has(devika)).toBe(false);
  });
  expect(state.members.get(general)?.has(bob)).toBe(true);
  expect(await linked.findByText('No group is linked.')).toBeInTheDocument();
});

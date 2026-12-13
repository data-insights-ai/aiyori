// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockAccounts } from '../../../identity/mocks/identity';
import { state } from '../../mocks/chatState';
import { channelDetailsPage, chatPages, general, renderChat } from '../../testing';

// A channel's link previews of new links on the mocks, signed in as Ada,
// an admin who owns #general.

const pages = [...chatPages, channelDetailsPage];
const channel = (id: string) => state.channels.find((c) => c.id === id);

test('an owner turns off previews of new links in a channel', async () => {
  renderChat(`/channels/${general}/details`, pages);
  const section = within(await screen.findByRole('region', { name: 'Link previews' }));
  expect(section.getByText('Yes')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  const box = section.getByRole('checkbox', { name: /Previews of new links/ });
  expect(box).toBeChecked();
  await userEvent.click(box);
  await userEvent.click(section.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(channel(general)).toMatchObject({ linkPreviews: false });
  });
  expect(await section.findByText('No')).toBeInTheDocument();
});

test('a member who does not own the channel does not see the switch', async () => {
  const [ada, bob] = mockAccounts();
  const c = channel(general);
  if (!ada || !bob || !c) throw new Error('no seed');
  const owner = c.createdBy;
  Object.assign(c, { createdBy: bob.id });
  ada.role = 'member';
  try {
    renderChat(`/channels/${general}/details`, pages);
    await screen.findByRole('region', { name: 'About' });
    expect(screen.queryByRole('region', { name: 'Link previews' })).not.toBeInTheDocument();
  } finally {
    ada.role = 'admin';
    Object.assign(c, { createdBy: owner });
  }
});

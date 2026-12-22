// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { resetWorkspaceMock } from '../../../workspace/mocks/workspace';
import { mockAccounts } from '../../../identity/mocks/identity';
import { channelDetailsPage, chatPages, general, renderChat } from '../../testing';
import { state } from '../../mocks/chatState';

// A channel's autonomy (docs/explanation/documents-and-polls.md) on the mocks, signed in as Ada, an
// admin who owns #general; the workspace acts by default.

const autonomyOfGeneral = () => state.channels.find((c) => c.id === general)?.autonomy;

async function openSection() {
  renderChat(`/channels/${general}/details`, [...chatPages, channelDetailsPage]);
  return within(await screen.findByRole('region', { name: 'Autonomy' }));
}

/** Makes Ada a plain member and Bob the owner of #general, until the
 * returned function restores both. */
function adaAsMember(): () => void {
  const [ada, bob] = mockAccounts();
  const channel = state.channels.find((c) => c.id === general);
  if (!ada || !bob || !channel) throw new Error('no seed');
  const { createdBy } = channel;
  channel.createdBy = bob.id;
  ada.role = 'member';
  return () => {
    channel.createdBy = createdBy;
    ada.role = 'admin';
  };
}

afterEach(() => {
  resetWorkspaceMock();
});

test('an owner sets the channel to propose, and back to the workspace default', async () => {
  const section = await openSection();
  expect(section.getByText('Workspace default: act')).toBeInTheDocument();
  expect(section.getByText(/count at once/)).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('radio', { name: /^Propose/ }));
  await userEvent.click(section.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(autonomyOfGeneral()).toBe('propose');
  });
  await waitFor(() => {
    expect(section.getByText('Propose')).toBeInTheDocument();
  });
  expect(section.getByText(/wait until a person here accepts/)).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('radio', { name: /^Workspace default/ }));
  await userEvent.click(section.getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(autonomyOfGeneral()).toBeUndefined();
  });
});

test('a member reads the autonomy but cannot change it', async () => {
  const restore = adaAsMember();
  try {
    const section = await openSection();
    expect(section.getByText('Workspace default: act')).toBeInTheDocument();
    expect(section.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
  } finally {
    restore();
  }
});

test('a workspace held to propose shows the choice locked, with the reason', async () => {
  resetWorkspaceMock({ autonomyHeld: true });
  const section = await openSection();
  expect(section.getByText('Propose')).toBeInTheDocument();
  expect(section.getByText(/administrators hold every channel/)).toBeInTheDocument();
  expect(section.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

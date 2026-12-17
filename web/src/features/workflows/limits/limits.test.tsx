// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { bumpChannelLimitsMock, setChannelLimitsManageable } from '../mocks/limits';

// A channel's workflow limits in its settings on the mocks, signed in as
// Ada, who owns #general; the workspace's policy is the default.

async function openLimits() {
  renderChat(`/channels/${general}/details`, [...chatPages, channelDetailsPage]);
  return screen.findByRole('region', { name: 'Workflow limits' });
}

test('an owner sets a limit within the workspace, and one above it is marked on its field', async () => {
  const section = await openLimits();
  await userEvent.click(within(section).getByRole('button', { name: 'Edit' }));
  const perHour = within(section).getByRole('spinbutton', {
    name: 'Runs of one workflow per hour',
  });
  await userEvent.type(perHour, '121');
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(perHour).toHaveAccessibleDescription("Above the workspace's value of 120.");
  expect(perHour).toBeInvalid();
  await userEvent.clear(perHour);
  await userEvent.type(perHour, '60');
  await userEvent.type(
    within(section).getByRole('spinbutton', { name: 'Keep run data (days)' }),
    '7',
  );
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByText('60 (workspace: 120)')).toBeInTheDocument();
  expect(within(section).getByText('7 days')).toBeInTheDocument();
});

test('an owner sees a change someone made meanwhile as a conflict and reloads', async () => {
  const section = await openLimits();
  await userEvent.click(within(section).getByRole('button', { name: 'Edit' }));
  await userEvent.type(
    within(section).getByRole('spinbutton', { name: 'Runs of one workflow at once' }),
    '2',
  );
  bumpChannelLimitsMock(general);
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(
    await within(section).findByText(/Someone changed these limits meanwhile/),
  ).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: 'Reload' }));
  await userEvent.type(
    within(section).getByRole('spinbutton', { name: 'Runs of one workflow at once' }),
    '2',
  );
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByText('2 (workspace: 10)')).toBeInTheDocument();
});

test('a member reads the limits and cannot change them', async () => {
  setChannelLimitsManageable(false);
  const section = await openLimits();
  expect(within(section).getByText('120, as the workspace')).toBeInTheDocument();
  expect(within(section).queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

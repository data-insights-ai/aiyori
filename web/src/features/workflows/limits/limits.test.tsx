// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { changeChannelLimitsMock, setChannelLimitsManageable } from '../mocks/limits';

// A channel's workflow limits on its Workflows tab on the mocks, signed in
// as Ada, who owns #general; the workspace's policy is the default.

async function openLimits() {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  return screen.findByRole('region', { name: 'Workflow limits' });
}

/** Opens the section's fields; perHour is the runs per hour's. */
async function editLimits() {
  const section = await openLimits();
  await userEvent.click(within(section).getByRole('button', { name: 'Edit' }));
  const perHour = within(section).getByRole('spinbutton', {
    name: 'Runs of one workflow per hour',
  });
  return { section, perHour };
}

test('an owner sets a limit within the workspace, and one above it is marked on its field', async () => {
  const { section, perHour } = await editLimits();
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

test('a value below the lowest of a limit, or an interval above a day, is marked on its field', async () => {
  const { section, perHour } = await editLimits();
  const interval = within(section).getByRole('spinbutton', {
    name: 'Shortest schedule interval (minutes)',
  });
  await userEvent.type(perHour, '0');
  await userEvent.type(interval, '1441');
  expect(perHour).toHaveAccessibleDescription('At least 1.');
  expect(perHour).toBeInvalid();
  expect(interval).toHaveAccessibleDescription('At most 1440.');
  expect(interval).toBeInvalid();
});

// The other owner's change comes with its event, which refetches the
// limits under the open form: the form still sends the version it started
// from, or theirs would be lost without a word.
test('an owner sees a change someone made meanwhile as a conflict and reloads', async () => {
  const get = vi.spyOn(api, 'GET');
  onTestFinished(() => {
    get.mockRestore();
  });
  const section = await openLimits();
  await userEvent.click(within(section).getByRole('button', { name: 'Edit' }));
  await userEvent.type(
    within(section).getByRole('spinbutton', { name: 'Runs of one workflow at once' }),
    '2',
  );
  const before = get.mock.calls.length;
  changeChannelLimitsMock(general, { runsPerHour: 5 });
  await waitFor(() => {
    expect(get.mock.calls.slice(before).map((c: unknown[]) => c[0])).toContain(
      '/channels/{channelId}/workflow-limits',
    );
  });
  await Promise.all(get.mock.results.map((r) => r.value as Promise<unknown>));
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(
    await within(section).findByText(/Someone changed these limits meanwhile/),
  ).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: 'Reload' }));
  await waitFor(() => {
    expect(
      within(section).getByRole('spinbutton', { name: 'Runs of one workflow per hour' }),
    ).toHaveValue(5);
  });
  await userEvent.type(
    within(section).getByRole('spinbutton', { name: 'Runs of one workflow at once' }),
    '2',
  );
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByText('2 (workspace: 10)')).toBeInTheDocument();
  expect(within(section).getByText('5 (workspace: 120)')).toBeInTheDocument();
});

test('a member reads the limits and cannot change them', async () => {
  setChannelLimitsManageable(false);
  const section = await openLimits();
  expect(within(section).getByText('120, as the workspace')).toBeInTheDocument();
  expect(within(section).queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

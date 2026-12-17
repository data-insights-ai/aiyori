// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { useTopic } from '../../../realtime/useTopic';
import { renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { bumpWorkflowPolicyMock } from '../mocks/policy';
import { changed, state } from '../mocks/workflowState';
import { WorkflowsOverview } from './WorkflowsOverview';

// The admins' overview on the mocks, signed in as Ada, an admin: #general's
// workflows, and the workspace's policy at its defaults.

/** The overview with the caller's own topic beside it, which the shell
 * follows. */
function Page() {
  useTopic(`user:${mockAccounts()[0]?.id ?? ''}`);
  return <WorkflowsOverview />;
}

function renderOverview() {
  renderChat('/admin/workflows', [{ path: '/admin/workflows', component: Page }]);
}

test('an admin sees every workflow with its channel, and opens one there', async () => {
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workflows' });
  const standup = await within(list).findByRole('heading', { name: 'Daily standup' });
  await waitFor(() => {
    expect(standup.parentElement).toHaveTextContent(/general.*On a schedule.*acts for Ada Admin/);
  });
  expect(within(list).getByRole('heading', { name: 'Welcome new members' })).toBeInTheDocument();
  await userEvent.click(within(standup).getByRole('button'));
  const dialog = await screen.findByRole('dialog', { name: /Daily standup/ });
  expect(within(dialog).getByText('Channel').nextSibling).toHaveTextContent('general');
});

test("another person's change reaches the open overview without a reload", async () => {
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workflows' });
  await within(list).findByRole('heading', { name: 'Daily standup' });
  const standup = state.workflows.find((w) => w.name === 'Daily standup');
  if (!standup) throw new Error('no standup');
  standup.name = 'Morning standup';
  changed(standup);
  expect(await within(list).findByRole('heading', { name: 'Morning standup' })).toBeInTheDocument();
});

/** Opens the policy's form; perHour is the runs per hour's field. */
async function editPolicy() {
  renderOverview();
  const section = await screen.findByRole('region', { name: 'Workflow policy' });
  await userEvent.click(within(section).getByRole('button', { name: 'Edit' }));
  const perHour = within(section).getByRole('spinbutton', {
    name: 'Runs of one workflow per hour',
  });
  await userEvent.clear(perHour);
  return { section, perHour };
}

test('the policy names its limits for the workspace, not for one channel', async () => {
  const { section } = await editPolicy();
  expect(
    within(section).getByRole('spinbutton', { name: 'Workflows per channel' }),
  ).toBeInTheDocument();
  expect(within(section).queryByText('Workflows in this channel')).not.toBeInTheDocument();
});

test('an admin edits the policy within the operator ceilings', async () => {
  const { section, perHour } = await editPolicy();
  await userEvent.type(perHour, '1001');
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(perHour).toHaveAccessibleDescription('From 1 to 1000.');
  expect(perHour).toBeInvalid();
  await userEvent.clear(perHour);
  await userEvent.type(perHour, '60');
  await userEvent.click(within(section).getByRole('radio', { name: /Admins only/ }));
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByText('Admins only')).toBeInTheDocument();
  expect(within(section).getByText('60')).toBeInTheDocument();
});

test("another admin's change meanwhile is a conflict, and Reload starts from it", async () => {
  const { section, perHour } = await editPolicy();
  await userEvent.type(perHour, '60');
  bumpWorkflowPolicyMock();
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(
    await within(section).findByText(/Another admin changed the policy meanwhile/),
  ).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: 'Reload' }));
  expect(perHour).toHaveValue(120);
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByRole('button', { name: 'Edit' })).toBeInTheDocument();
});

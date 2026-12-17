// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { setWorkflowsManageable } from '../mocks/workflowState';

// #general's Workflows tab on the mocks, signed in as Ada: a standup on a
// schedule, a welcome the engine paused after failed runs, and a command.

async function openTab() {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  return screen.findByRole('region', { name: 'Workflows' });
}

async function openWorkflow(name: RegExp) {
  const tab = await openTab();
  await userEvent.click(await within(tab).findByRole('button', { name }));
  return screen.findByRole('dialog');
}

test('a channel lists its workflows with their state and whom they act for', async () => {
  const tab = await openTab();
  // The row: its name's heading, the detail line beside it and the state.
  const row = async (name: RegExp) =>
    (await within(tab).findByRole('heading', { name })).parentElement?.parentElement;
  expect(await row(/Daily standup/)).toHaveTextContent(/On a scheduleacts for Ada Admin.*On$/);
  expect(await row(/Welcome new members/)).toHaveTextContent(/Paused$/);
});

test('the keyboard opens a workflow, and Escape returns to its row', async () => {
  const tab = await openTab();
  const row = await within(tab).findByRole('button', { name: /Daily standup/ });
  row.focus();
  await userEvent.keyboard('{Enter}');
  const dialog = await screen.findByRole('dialog', { name: /Daily standup/ });
  await userEvent.keyboard('{Escape}');
  expect(dialog).not.toBeInTheDocument();
  expect(within(tab).getByRole('button', { name: /Daily standup/ })).toHaveFocus();
});

test('a member reads a workflow and its runs but changes nothing', async () => {
  setWorkflowsManageable(false);
  const dialog = await openWorkflow(/Welcome new members/);
  expect(within(dialog).getByText('Too many runs in a row failed.')).toBeInTheDocument();
  expect(within(dialog).queryByRole('button', { name: 'Resume' })).not.toBeInTheDocument();
  expect(within(dialog).queryByRole('button', { name: /Delete/ })).not.toBeInTheDocument();
});

test('a member reads a workflow’s own autonomy but cannot change it', async () => {
  setWorkflowsManageable(false);
  const dialog = await openWorkflow(/Daily standup/);
  const autonomy = within(within(dialog).getByRole('region', { name: 'Autonomy' }));
  expect(autonomy.getByText('Follows the channel')).toBeInTheDocument();
  expect(autonomy.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

test('a manager makes a workflow propose in every channel', async () => {
  const dialog = await openWorkflow(/Daily standup/);
  const autonomy = within(within(dialog).getByRole('region', { name: 'Autonomy' }));
  await userEvent.click(autonomy.getByRole('button', { name: 'Edit' }));
  await userEvent.click(autonomy.getByRole('radio', { name: /^Propose/ }));
  await userEvent.click(autonomy.getByRole('button', { name: 'Save' }));
  // The dialog renders again once the workflow refetches.
  const saved = () => within(screen.getByRole('region', { name: 'Autonomy' }));
  await waitFor(() => {
    expect(saved().getByText('Propose')).toBeInTheDocument();
  });
  expect(
    saved().getByText(/waits until a person confirms it, in every channel/),
  ).toBeInTheDocument();
});

test('a manager resumes a paused workflow, which then says no reason', async () => {
  const dialog = await openWorkflow(/Welcome new members/);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Resume' }));
  expect(await within(dialog).findByRole('button', { name: 'Turn off' })).toBeInTheDocument();
  expect(within(dialog).queryByText('Paused because')).not.toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Turn off' }));
  expect(await within(dialog).findByRole('button', { name: 'Turn on' })).toBeInTheDocument();
});

test('a manager starts a command workflow with its input, and its run opens', async () => {
  const dialog = await openWorkflow(/Ask for help/);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Start' }));
  const start = await screen.findByRole('dialog', { name: /Start Ask for help/ });
  await userEvent.type(within(start).getByRole('textbox', { name: 'Input' }), 'printer');
  await userEvent.click(within(start).getByRole('button', { name: 'Start' }));
  const run = await screen.findByRole('dialog', { name: /Ask for help/ });
  expect(await within(run).findByText('Command')).toBeInTheDocument();
  await userEvent.click(within(run).getByRole('button', { name: 'Back to Ask for help' }));
  expect(
    await within(await screen.findByRole('dialog')).findByRole('region', { name: 'Latest runs' }),
  ).toBeInTheDocument();
});

test('a manager deletes a workflow after confirming', async () => {
  const dialog = await openWorkflow(/Ask for help/);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete workflow' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete Ask for help' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete workflow' }));
  const tab = screen.getByRole('region', { name: 'Workflows' });
  await within(tab).findByRole('button', { name: /Daily standup/ });
  expect(within(tab).queryByRole('button', { name: /Ask for help/ })).not.toBeInTheDocument();
});

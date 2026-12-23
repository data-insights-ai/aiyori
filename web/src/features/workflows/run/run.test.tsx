// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { bumpWorkflowMock, setWorkflowsManageable } from '../mocks/workflowState';

// A run of #general's standup on the mocks, signed in as Ada: one went
// through, asking and summing up with an assistant; the latest failed.

/** Opens a workflow's run that ended in `runState` ("Succeeded"). */
async function openRun(runState: string, workflow = 'Daily standup') {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  const tab = await screen.findByRole('region', { name: 'Workflows' });
  await userEvent.click(await within(tab).findByRole('button', { name: new RegExp(workflow) }));
  const runs = await screen.findByRole('region', { name: 'Latest runs' });
  const rows = await within(runs).findAllByRole('heading', { level: 3 });
  const row = rows.find((h) => h.parentElement?.parentElement?.textContent.includes(runState));
  if (!row) throw new Error(`no ${runState} run`);
  await userEvent.click(within(row).getByRole('button'));
  return screen.findByRole('dialog', { name: new RegExp(workflow) });
}

/** The steps in a list, at any depth: a step's details are list items too. */
const stepsIn = (list: HTMLElement) =>
  within(list)
    .getAllByRole('listitem')
    .filter((li) => li.parentElement?.tagName === 'OL');

test('a run lists its steps with their state, the message one posted, and its cost', async () => {
  const run = await openRun('Succeeded');
  const [ask, sum] = stepsIn(await within(run).findByRole('list', { name: 'Steps' }));
  expect(ask).toHaveTextContent(/^ask.*Succeeded/);
  expect(sum).toHaveTextContent(/^sum.*Ask an agent.*Succeeded/);
  const link = within(run).getByRole('link', { name: 'Open message of step ask' });
  expect(link.getAttribute('href')).toMatch(/^\/messages\//);
  // Its name begins with what it shows (WCAG 2.5.3, label in name).
  expect(link.getAttribute('aria-label')?.startsWith(link.textContent)).toBe(true);
  expect(within(run).getByText('$0.0123')).toBeInTheDocument();
  expect(within(run).queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
});

test('a manager retries a failed run, which runs again and may be canceled', async () => {
  const run = await openRun('Failed');
  await within(run).findByRole('list', { name: 'Steps' });
  // The run's reason and its failed step's.
  expect(within(run).getAllByText('A step failed.')).toHaveLength(2);
  await userEvent.click(within(run).getByRole('button', { name: 'Retry' }));
  expect(await within(run).findByText('Running')).toBeInTheDocument();
  expect(within(run).getByRole('button', { name: 'Cancel run' })).toBeInTheDocument();
});

test('a member reads a run without its cost or actions', async () => {
  setWorkflowsManageable(false);
  const run = await openRun('Failed');
  await within(run).findByRole('heading', { name: 'Steps' });
  expect(within(run).queryByText('Cost')).not.toBeInTheDocument();
  expect(within(run).queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
});

test('a run shows every step of its version, the branch taken and what did not run', async () => {
  const run = await openRun('Failed', 'Welcome new members');
  const taken = await within(run).findByRole('region', { name: /^Branch 2 of 2.*\(taken\)$/ });
  expect(stepsIn(taken)[0]).toHaveTextContent(/^hi.*Failed/);
  const other = within(run).getByRole('region', { name: /^Branch 1 of 2.*\(not taken\)$/ });
  expect(stepsIn(other)[0]).toHaveTextContent(/^later.*Not run/);
});

test('a step picked in the graph is marked in the list', async () => {
  // jsdom lays nothing out; the graph draws once it has a width.
  const rect = vi
    .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
    .mockReturnValue(new DOMRect(0, 0, 800, 560));
  const run = await openRun('Failed', 'Welcome new members');
  await userEvent.click(await within(run).findByRole('button', { name: /^hi.*Failed/ }));
  const marked = stepsIn(run).filter((li) => li.getAttribute('aria-current') === 'step');
  expect(marked).toHaveLength(1);
  expect(marked[0]).toHaveTextContent(/^hi/);
  rect.mockRestore();
});

test('a run whose version is gone still lists the steps it reached', async () => {
  renderChat(`/channels/${general}/details/workflows`, [...chatPages, channelDetailsPage]);
  await screen.findByRole('region', { name: 'Workflows' });
  bumpWorkflowMock('Daily standup');
  const run = await openRun('Succeeded');
  const steps = within(await within(run).findByRole('list', { name: 'Steps' }));
  expect(steps.getByText('sum')).toBeInTheDocument();
  expect(within(run).queryByText('Not run')).not.toBeInTheDocument();
});

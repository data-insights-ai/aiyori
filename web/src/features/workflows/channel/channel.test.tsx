// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { channelDetailsPage, chatPages, general, renderChat } from '../../chat/testing';
import { mockLabelOn } from '../../chat/mocks/labels';
import { addCommand } from '../../integrations/mocks/integrationState';
import { NewWorkflowPage, WorkflowBuilderPage } from '../builder';
import { builderSearch, newWorkflowSearch } from '../builderLink';
import { mockWorkspaceWorkflow, setWorkflowsManageable, state } from '../mocks/workflowState';

// #general's Workflows tab on the mocks, signed in as Ada: a standup on a
// schedule, a welcome the engine paused after failed runs, and a command.

/** The builder's pages, which the tab's New workflow and Edit open. */
const builderPages = [
  { path: '/workflows/new', component: NewWorkflowPage, validateSearch: newWorkflowSearch },
  { path: '/workflows/$workflowId', component: WorkflowBuilderPage, validateSearch: builderSearch },
];

async function openTab() {
  renderChat(`/channels/${general}/details/workflows`, [
    ...chatPages,
    channelDetailsPage,
    ...builderPages,
  ]);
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
    (await within(tab).findByRole('heading', { name })).closest('.di-record');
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

test('the start of a run goes back to the button that opened it, and the record to its row', async () => {
  const tab = await openTab();
  (await within(tab).findByRole('button', { name: /Ask for help/ })).focus();
  await userEvent.keyboard('{Enter}');
  const record = () => screen.findByRole('dialog', { name: /Ask for help/ });
  const button = async (name: string) => within(await record()).findByRole('button', { name });
  (await button('Start')).focus();
  await userEvent.keyboard('{Enter}');
  await screen.findByRole('dialog', { name: /Start Ask for help/ });
  await userEvent.keyboard('{Escape}');
  await waitFor(async () => {
    expect(await button('Start')).toHaveFocus();
  });
  await userEvent.keyboard('{Escape}');
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  expect(within(tab).getByRole('button', { name: /Ask for help/ })).toHaveFocus();
  // The next workflow opens as any record does, not on its Edit button.
  within(tab)
    .getByRole('button', { name: /Daily standup/ })
    .focus();
  await userEvent.keyboard('{Enter}');
  const next = await screen.findByRole('dialog', { name: /Daily standup/ });
  await waitFor(() => {
    expect(next).toContainElement(document.activeElement as HTMLElement);
  });
  expect(within(next).getByRole('button', { name: 'Edit' })).not.toHaveFocus();
});

test("the browser's Back closes a workflow, which then opens again as any record does", async () => {
  const router = renderChat(`/channels/${general}/details/workflows`, [
    ...chatPages,
    channelDetailsPage,
  ]);
  const tab = await screen.findByRole('region', { name: 'Workflows' });
  (await within(tab).findByRole('button', { name: /Ask for help/ })).focus();
  await userEvent.keyboard('{Enter}');
  await screen.findByRole('dialog', { name: /Ask for help/ });
  act(() => {
    router.history.back();
  });
  await waitFor(() => {
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  });
  within(tab)
    .getByRole('button', { name: /Ask for help/ })
    .focus();
  await userEvent.keyboard('{Enter}');
  const again = await screen.findByRole('dialog', { name: /Ask for help/ });
  await waitFor(() => {
    expect(again).toContainElement(document.activeElement as HTMLElement);
  });
  expect(within(again).getByRole('button', { name: 'Edit' })).not.toHaveFocus();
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
  expect(autonomy.queryByRole('button', { name: 'Edit autonomy' })).not.toBeInTheDocument();
});

test('a manager makes a workflow propose in every channel', async () => {
  const dialog = await openWorkflow(/Daily standup/);
  const autonomy = within(within(dialog).getByRole('region', { name: 'Autonomy' }));
  // Its own Edit, beside the workflow's.
  await userEvent.click(autonomy.getByRole('button', { name: 'Edit autonomy' }));
  await userEvent.click(autonomy.getByRole('radio', { name: /^Propose/ }));
  await userEvent.click(autonomy.getByRole('button', { name: 'Save' }));
  // The dialog renders again once the workflow refetches.
  const saved = () => within(screen.getByRole('region', { name: 'Autonomy' }));
  await waitFor(() => {
    expect(saved().getByText('Propose')).toBeInTheDocument();
  });
  expect(
    saved().getByText(/waits until a person accepts it, in every channel/),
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
  const run = await screen.findByRole('dialog', { name: /^(?!Start).*Ask for help/ });
  expect(await within(run).findByText('Command')).toBeInTheDocument();
  await userEvent.click(within(run).getByRole('button', { name: 'Back to Ask for help' }));
  expect(
    await within(await screen.findByRole('dialog')).findByRole('region', { name: 'Latest runs' }),
  ).toBeInTheDocument();
});

test('a manager creates a workflow in the builder, and the list shows it', async () => {
  const tab = await openTab();
  await userEvent.click(within(tab).getByRole('button', { name: 'New workflow' }));
  await screen.findByRole('heading', { name: 'New workflow', level: 1 });
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Greet');
  await userEvent.selectOptions(
    await screen.findByRole('combobox', { name: 'Starts' }),
    'When someone joins',
  );
  await userEvent.click(screen.getByRole('button', { name: 'Add step at the end' }));
  const add = await screen.findByRole('dialog', { name: 'Add step' });
  await userEvent.selectOptions(
    within(add).getByRole('combobox', { name: 'Kind of the next step' }),
    'Post a message',
  );
  await userEvent.click(within(add).getByRole('button', { name: 'Add step' }));
  const form = await screen.findByRole('region', { name: 'Step 1: Post a message' });
  await userEvent.type(within(form).getByRole('textbox', { name: 'Text' }), 'Welcome!');
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  // Saved, the address is the workflow's own builder; its way back the tab.
  await screen.findByRole('heading', { name: 'Greet', level: 1 });
  await userEvent.click(screen.getByRole('link', { name: 'Workflows' }));
  expect(
    await within(await screen.findByRole('region', { name: 'Workflows' })).findByRole('button', {
      name: /Greet/,
    }),
  ).toBeInTheDocument();
});

test('an exported workflow is imported into the draft of a new one, and saved', async () => {
  const files: Blob[] = [];
  vi.spyOn(URL, 'createObjectURL').mockImplementation((b) => {
    files.push(b as Blob);
    return 'blob:x';
  });
  const dialog = await openWorkflow(/Ask for help/);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Export' }));
  const text = (await files[0]?.text()) ?? '';
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
  const tab = await screen.findByRole('region', { name: 'Workflows' });
  await userEvent.click(within(tab).getByRole('button', { name: 'New workflow' }));
  const input = await screen.findByLabelText('Import a file', { selector: 'input' });
  await userEvent.upload(input, new File(['nothing'], 'x.json', { type: 'application/json' }));
  expect(await screen.findByText('This is not the file of a workflow.')).toBeInTheDocument();
  const copy = text.replace('Ask for help', 'Ask again').replace('"help"', '"again"');
  await userEvent.upload(input, new File([copy], 'x.json', { type: 'application/json' }));
  expect(await screen.findByText(/The file is in the draft/)).toBeInTheDocument();
  expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Ask again');
  expect(state.workflows.some((w) => w.name === 'Ask again')).toBe(false);
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await screen.findByRole('heading', { name: 'Ask again', level: 1 });
  const [saved, original] = ['Ask again', 'Ask for help'].map((n) =>
    state.workflows.find((w) => w.name === n),
  );
  expect(saved?.definition.steps).toEqual(original?.definition.steps);
});

test('Edit opens the builder of the workflow, a page of its own', async () => {
  const dialog = await openWorkflow(/Daily standup/);
  await userEvent.click(within(dialog).getByRole('button', { name: 'Edit' }));
  expect(
    await screen.findByRole('heading', { name: 'Daily standup', level: 1 }),
  ).toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: 'When' })).toBeInTheDocument();
});

test('a channel lists the workspace workflows its labels bring, each with its label, and their runs there alone', async () => {
  mockLabelOn(general, 'customer');
  const report = mockWorkspaceWorkflow('Weekly report', 'customer');
  mockWorkspaceWorkflow('Project digest', 'project');
  const run = (channelId: string, trigger: string) => ({
    id: crypto.randomUUID(),
    workflowId: report.id,
    version: 1,
    channelId,
    state: 'succeeded' as const,
    trigger,
    steps: [],
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  });
  state.runs.push(run(general, 'command'), run(crypto.randomUUID(), 'schedule'));
  const tab = await openTab();
  const row = (await within(tab).findByRole('heading', { name: /Weekly report/ })).closest(
    '.di-record',
  );
  await waitFor(() => {
    expect(row).toHaveTextContent(/via label customer.*acts for its own account/);
  });
  // A label the channel lacks brings nothing.
  expect(within(tab).queryByRole('button', { name: /Project digest/ })).not.toBeInTheDocument();
  await userEvent.click(within(tab).getByRole('button', { name: /Weekly report/ }));
  const dialog = await screen.findByRole('dialog', { name: /Weekly report/ });
  expect(within(dialog).getByText('Place').nextSibling).toHaveTextContent('via label customer');
  const runs = await within(dialog).findByRole('region', { name: 'Latest runs' });
  expect(await within(runs).findByText(/Command/)).toBeInTheDocument();
  // The run in another labelled channel is that channel's.
  expect(within(runs).queryByText(/Schedule/)).not.toBeInTheDocument();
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

test('an admin resumes a workspace workflow in this channel alone, where it paused', async () => {
  mockLabelOn(general, 'customer');
  const report = mockWorkspaceWorkflow('Weekly report', 'customer');
  const elsewhere = crypto.randomUUID();
  report.pauses = [
    { channelId: general, reason: 'agentLimit', pausedAt: '2026-12-14T10:00:00Z' },
    { channelId: elsewhere, reason: 'failures', pausedAt: '2026-12-14T11:00:00Z' },
  ];
  const dialog = await openWorkflow(/Weekly report/);
  expect(within(dialog).getByText('Paused because').nextSibling).toHaveTextContent(
    'Its agent reached a limit.',
  );
  await userEvent.click(within(dialog).getByRole('button', { name: 'Resume in this channel' }));
  expect(await within(dialog).findByRole('button', { name: 'Turn off' })).toBeInTheDocument();
  // The other channel stays paused.
  expect(report.pauses).toEqual([expect.objectContaining({ channelId: elsewhere })]);
});

test('a workflow whose command an integration took since says so to its owners', async () => {
  addCommand({
    name: 'help',
    description: 'Open a ticket',
    visibility: 'public',
  });
  const tab = await openTab();
  const row = (await within(tab).findByRole('heading', { name: /Ask for help/ })).closest(
    '.di-record',
  );
  await waitFor(() => {
    expect(row).toHaveTextContent(
      "/help is now another command, such as an integration's; this workflow no longer starts from it",
    );
  });
  await userEvent.click(within(tab).getByRole('button', { name: /Ask for help/ }));
  const dialog = await screen.findByRole('dialog', { name: /Ask for help/ });
  expect(
    within(dialog).getByText(
      "/help is now another command, such as an integration's; this workflow no longer starts from it",
    ),
  ).toBeInTheDocument();
});

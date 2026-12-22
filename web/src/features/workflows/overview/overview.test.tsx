// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { server } from '../../../mocks/server';
import { useTopic } from '../../../realtime/useTopic';
import { renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { bumpWorkflowPolicyMock } from '../mocks/policy';
import { mockLabelId, mockLabelOn } from '../../chat/mocks/labels';
import { changed, current, mockWorkspaceWorkflow, state } from '../mocks/workflowState';
import { NewWorkflowPage, WorkflowBuilderPage } from '../builder';
import { builderSearch, newWorkflowSearch } from '../builderLink';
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
  renderChat('/admin/workflows', [
    { path: '/admin/workflows', component: Page },
    { path: '/workflows/new', component: NewWorkflowPage, validateSearch: newWorkflowSearch },
    {
      path: '/workflows/$workflowId',
      component: WorkflowBuilderPage,
      validateSearch: builderSearch,
    },
  ]);
}

test('an admin sees every workflow with its channel, and opens one there', async () => {
  renderOverview();
  const list = await screen.findByRole('region', { name: "Channels' workflows" });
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
  const list = await screen.findByRole('region', { name: "Channels' workflows" });
  await within(list).findByRole('heading', { name: 'Daily standup' });
  const standup = state.workflows.find((w) => w.name === 'Daily standup');
  if (!standup) throw new Error('no standup');
  standup.name = 'Morning standup';
  changed(standup);
  expect(await within(list).findByRole('heading', { name: 'Morning standup' })).toBeInTheDocument();
});

test('the workspace workflows are listed by their label, apart from the channels', async () => {
  mockWorkspaceWorkflow('Weekly report', 'project');
  mockWorkspaceWorkflow('Account check', 'customer');
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  const names = async () =>
    (await within(list).findAllByRole('heading', { level: 3 }))
      .map((h) => h.textContent)
      .filter((name) => name !== 'Workspace workflows');
  await waitFor(async () => {
    // The seed's check-in is on the label customer too.
    expect(await names()).toEqual(['Account check', 'Customer check-in', 'Weekly report']);
  });
  expect(
    within(list).getByRole('heading', { name: 'Weekly report' }).parentElement,
  ).toHaveTextContent(/via label project.*acts for its own account/);
  const channels = screen.getByRole('region', { name: "Channels' workflows" });
  expect(
    within(channels).queryByRole('heading', { name: 'Weekly report' }),
  ).not.toBeInTheDocument();
});

test('the workspace workflows are paged apart from the channels’ workflows', async () => {
  const { workflows } = current();
  const standup = workflows.find((w) => w.name === 'Daily standup');
  if (!standup) throw new Error('no standup');
  for (let i = 0; i < 60; i++) {
    workflows.push({ ...standup, id: crypto.randomUUID(), name: `Standup ${String(i)}` });
  }
  // Last by id: past the first page of all the overview's workflows, on
  // the first of the workspace's own.
  const late = mockWorkspaceWorkflow('Late report', 'customer');
  late.id = 'ffffffff-ffff-7fff-bfff-ffffffffffff';
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  expect(await within(list).findByRole('heading', { name: 'Late report' })).toBeInTheDocument();
  expect(within(list).queryByText('No workspace workflows yet')).not.toBeInTheDocument();
});

test('a new workflow is not marked wrong before anyone filled it in', async () => {
  const checked = new Promise<void>((resolve) => {
    server.events.on('response:mocked', ({ request }) => {
      if (request.url.endsWith('/workflow-validations')) resolve();
    });
  });
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  await userEvent.click(within(list).getByRole('button', { name: 'New workflow' }));
  const name = await screen.findByRole('textbox', { name: 'Name' });
  await checked;
  const label = screen.getByRole('combobox', { name: /Place: channels with the label/ });
  expect(label).toHaveAccessibleDescription(/^The workflow runs in every channel/);
  await userEvent.type(name, 'W');
  await waitFor(() => {
    expect(label).toHaveAccessibleDescription('Choose a label of the workspace.');
  });
});

test('an admin creates a workspace workflow whose place is a label, and its steps act in the run’s channel', async () => {
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  await userEvent.click(within(list).getByRole('button', { name: 'New workflow' }));
  await screen.findByRole('heading', { name: 'New workflow', level: 1 });
  const editor = document.body;
  await userEvent.type(within(editor).getByRole('textbox', { name: 'Name' }), 'Weekly report');
  await userEvent.selectOptions(
    await within(editor).findByRole('combobox', { name: 'Starts' }),
    'When someone joins',
  );
  await userEvent.click(within(editor).getByRole('button', { name: 'Add step at the end' }));
  const add = await screen.findByRole('dialog', { name: 'Add step' });
  await userEvent.selectOptions(
    within(add).getByRole('combobox', { name: 'Kind of the next step' }),
    'Ask an agent',
  );
  await userEvent.click(within(add).getByRole('button', { name: 'Add step' }));
  const step = await screen.findByRole('region', { name: /^Step 1:/ });
  const place = within(step).getByRole('combobox', { name: 'Channel' });
  expect(within(place).getByRole('option', { name: "The run's channel" })).toBeInTheDocument();
  expect(within(place).queryByRole('option', { name: 'Another channel' })).not.toBeInTheDocument();
  const label = within(editor).getByRole('combobox', { name: /Place: channels with the label/ });
  await waitFor(() => {
    expect(label).toHaveAccessibleDescription('Choose a label of the workspace.');
  });
  await userEvent.selectOptions(
    label,
    await within(label).findByRole('option', { name: 'customer' }),
  );
  await userEvent.selectOptions(
    within(editor).getByRole('combobox', { name: 'Agent' }),
    await within(editor).findByRole('option', { name: 'Release Helper' }),
  );
  await userEvent.type(within(editor).getByRole('textbox', { name: /Instruction/ }), 'Report.');
  await userEvent.click(within(editor).getByRole('button', { name: 'Save version' }));
  await screen.findByRole('heading', { name: 'Weekly report', level: 1 });
  await userEvent.click(screen.getByRole('link', { name: 'Workflows' }));
  const back = await screen.findByRole('region', { name: 'Workspace workflows' });
  expect(await within(back).findByRole('heading', { name: 'Weekly report' })).toBeInTheDocument();
  const made = state.workflows.find((w) => w.name === 'Weekly report');
  expect(made).toMatchObject({ scope: 'workspace', labelId: mockLabelId('customer') });
  expect(made?.channelId).toBeUndefined();
  expect(made?.ownerId).toBeUndefined();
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

test('a workspace workflow says in how many channels it paused, and an admin resumes it in one', async () => {
  const w = mockWorkspaceWorkflow('Weekly report', 'project');
  const general = current().workflows.find((x) => x.name === 'Daily standup')?.channelId ?? '';
  const elsewhere = crypto.randomUUID();
  w.pauses = [
    { channelId: general, reason: 'failures', pausedAt: '2026-12-14T10:00:00Z' },
    { channelId: elsewhere, reason: 'agentLimit', pausedAt: '2026-12-14T11:00:00Z' },
  ];
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  const row = await within(list).findByRole('heading', { name: 'Weekly report' });
  await waitFor(() => {
    expect(row.parentElement?.parentElement).toHaveTextContent(/Paused in 2 channels$/);
  });
  await userEvent.click(within(row).getByRole('button'));
  const dialog = await screen.findByRole('dialog', { name: /Weekly report/ });
  const pauses = within(dialog).getByRole('region', { name: 'Paused in these channels' });
  // The channel the admin does not read is counted, not listed.
  expect(within(pauses).getAllByRole('button')).toHaveLength(1);
  await userEvent.click(await within(pauses).findByRole('button', { name: 'Resume in #general' }));
  await waitFor(() => {
    expect(row.parentElement?.parentElement).toHaveTextContent(/Paused in 1 channel$/);
  });
  expect(w.pauses).toEqual([expect.objectContaining({ channelId: elsewhere })]);
});

test('a workspace workflow says where a channel’s own workflow has its command', async () => {
  const w = mockWorkspaceWorkflow('Help desk', 'customer');
  w.definition = { ...w.definition, trigger: { kind: 'command', command: 'help' } };
  // #general has the label, and its own /help.
  const general = current().workflows.find((x) => x.name === 'Ask for help')?.channelId ?? '';
  mockLabelOn(general, 'customer');
  renderOverview();
  const list = await screen.findByRole('region', { name: 'Workspace workflows' });
  const row = await within(list).findByRole('heading', { name: 'Help desk' });
  await waitFor(() => {
    expect(row.parentElement?.parentElement).toHaveTextContent(
      "/help starts the channel's own workflow in 1 channel",
    );
  });
  await userEvent.click(within(row).getByRole('button'));
  const dialog = await screen.findByRole('dialog', { name: /Help desk/ });
  expect(
    within(dialog).getByText("/help starts the channel's own workflow in 1 channel"),
  ).toBeInTheDocument();
});

test("an admin turns people's own workflows off and sets how many each keeps", async () => {
  const { section, perHour } = await editPolicy();
  await userEvent.type(perHour, '120');
  await userEvent.click(within(section).getByRole('checkbox', { name: "People's own workflows" }));
  const perPerson = within(section).getByRole('spinbutton', { name: 'Workflows per person' });
  await userEvent.clear(perPerson);
  await userEvent.type(perPerson, '17');
  await userEvent.click(within(section).getByRole('button', { name: 'Save' }));
  expect(await within(section).findByText('Off')).toBeInTheDocument();
  expect(within(section).getByText('17')).toBeInTheDocument();
});

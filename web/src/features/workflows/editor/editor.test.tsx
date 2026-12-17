// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { general, renderPage } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { allowWorkflowStepKindsMock } from '../mocks/policy';
import { bumpWorkflowMock, resetWorkflowsMock, state } from '../mocks/workflowState';
import type { Workflow } from '../queries';
import type { Definition } from './draft';
import { WorkflowEditor } from '.';

// The editor on the mocks, whose catalog is the server's (mocks/kinds.json)
// and whose validateWorkflow marks absent needed fields at any depth.

function stored(definition: Definition): Workflow {
  return {
    id: crypto.randomUUID(),
    scope: 'channel',
    channelId: general,
    name: 'Greeting',
    enabled: true,
    version: 1,
    definition,
    autonomy: 'act',
    manageable: true,
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  };
}

/** Opens the editor on a workflow with this definition. */
async function edit(definition: Definition) {
  const w = stored(definition);
  resetWorkflowsMock([w]);
  renderPage(() => <WorkflowEditor channelId={general} workflow={w} onClose={() => {}} />);
  const dialog = await screen.findByRole('dialog', { name: /Edit Greeting/ });
  await within(dialog).findByRole('heading', { name: 'When' });
  return dialog;
}

/** Saves the draft and returns the definition the server stored. */
async function save(dialog: HTMLElement) {
  const before = state.workflows[0]?.version;
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  await waitFor(() => {
    expect(state.workflows[0]?.version).not.toBe(before);
  });
  return state.workflows[0]?.definition;
}

const step = (dialog: HTMLElement, n: number) =>
  within(dialog).getByRole('group', { name: new RegExp(`^Step ${String(n)}:`) });

const member = { kind: 'member' };

test('a text names a value of the trigger from the list "{{" opens, and a choice its option', async () => {
  const dialog = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi ' }] });
  const text = within(step(dialog, 1)).getByRole('textbox', { name: 'Text' });
  await userEvent.type(text, '{{{{');
  const values = await screen.findByRole('listbox', { name: /Values of the trigger/ });
  await userEvent.click(within(values).getByRole('option', { name: /Trigger: new member/ }));
  expect(text).toHaveValue('Hi {{trigger.member}}');
  await userEvent.selectOptions(
    within(step(dialog, 1)).getByRole('combobox', { name: 'Thread' }),
    'In the channel',
  );
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({ text: 'Hi {{trigger.member}}', thread: 'none' });
});

test('a number, a yes or no and a person given by the trigger', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [{ id: 'note', kind: 'entry', entryKind: 'question', text: 'Who are you?' }],
  });
  const card = step(dialog, 1);
  await userEvent.click(within(card).getByRole('checkbox', { name: 'Wait for a decision' }));
  await userEvent.type(
    within(card).getByRole('spinbutton', { name: 'Stop waiting after … minutes' }),
    '60',
  );
  await userEvent.click(within(card).getByRole('button', { name: 'Show matches' }));
  await userEvent.click(await screen.findByRole('option', { name: /Trigger: new member/ }));
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({
    wait: true,
    deadlineMinutes: 60,
    ownerId: '{{trigger.member}}',
  });
});

test("lists: times and weekdays typed or chosen, an ask's buttons one field each", async () => {
  const dialog = await edit({
    trigger: { kind: 'schedule', times: ['09:00'], timeZone: 'Europe/Vienna' },
    steps: [
      {
        id: 'ask',
        kind: 'ask',
        people: [mockAccounts()[1]?.id ?? ''],
        question: 'Ready?',
        actions: ['Yes'],
      },
    ],
  });
  const times = within(dialog).getByRole('textbox', { name: 'Times' });
  await userEvent.type(times, '17:30{Enter}');
  expect(within(dialog).getByRole('button', { name: 'Remove 17:30' })).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Show Weekdays' }));
  await userEvent.click(await screen.findByRole('option', { name: 'Friday' }));
  await userEvent.keyboard('{Escape}');
  const card = step(dialog, 1);
  await userEvent.click(within(card).getByRole('button', { name: 'Add to Buttons' }));
  const second = within(card).getByRole('textbox', { name: 'Buttons 2' });
  await userEvent.clear(second);
  await userEvent.type(second, 'Not today');
  const def = await save(dialog);
  expect(def?.trigger).toMatchObject({ times: ['09:00', '17:30'], weekdays: ['fri'] });
  expect(def?.steps[0]).toMatchObject({ actions: ['Yes', 'Not today'] });
});

test('a place is this channel, one the trigger gave or another; an assistant is chosen by name', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [{ id: 'sum', kind: 'assistant', assistantId: '', instruction: 'Welcome them.' }],
  });
  const card = step(dialog, 1);
  const place = within(card).getByRole('combobox', { name: 'Channel' });
  expect(within(place).getByRole('option', { name: 'This channel' })).toBeInTheDocument();
  await userEvent.selectOptions(place, 'Trigger: channel');
  await userEvent.selectOptions(
    within(card).getByRole('combobox', { name: 'Assistant' }),
    await within(card).findByRole('option', { name: 'Release Helper' }),
  );
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({ place: '{{trigger.place}}' });
  expect(def?.steps[0]?.assistantId).toMatch(/^[0-9a-f-]{36}$/);
  await userEvent.selectOptions(place, 'Another channel');
  expect(within(card).getByRole('combobox', { name: 'Channel: channel' })).toBeInTheDocument();
});

/** A condition on the new member whose one branch posts `post`. */
const checking = (post: Record<string, unknown>): Definition => ({
  trigger: member,
  steps: [
    {
      id: 'check',
      kind: 'condition',
      comparisons: [{ value: '{{trigger.member}}', op: 'empty' }],
      then: [{ id: 'say', kind: 'post', ...post }],
    },
  ],
});

test('a condition: comparisons on earlier values, its steps indented under its branches', async () => {
  const dialog = await edit(checking({ text: 'Nobody' }));
  const branch = within(dialog).getByRole('region', { name: 'Branch 1 of 2: If it holds' });
  expect(within(branch).getByRole('group', { name: 'Step 1: Post' })).toBeInTheDocument();
  expect(
    within(dialog).getByRole('region', { name: 'Branch 2 of 2: Otherwise' }),
  ).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add comparison' }));
  const second = within(dialog).getByRole('group', { name: 'Comparison 2' });
  await userEvent.selectOptions(
    within(second).getByRole('combobox', { name: 'Value' }),
    'Trigger: channel',
  );
  await userEvent.type(within(second).getByRole('textbox', { name: 'With' }), 'x');
  const def = await save(dialog);
  expect(def?.steps[0]?.comparisons).toEqual([
    { value: '{{trigger.member}}', op: 'empty' },
    { value: '{{trigger.place}}', op: 'equals', operand: 'x' },
  ]);
});

test('a kind or a field the editor does not know is shown as it is and kept', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [
      { id: 'later', kind: 'poll', question: 'Lunch?' },
      { id: 'hi', kind: 'post', text: 'Hi', color: 'blue' },
    ],
  });
  expect(
    within(step(dialog, 1)).getByRole('region', { name: /poll, which this release cannot edit/ }),
  ).toHaveTextContent('Lunch?');
  expect(within(step(dialog, 2)).getByRole('region', { name: 'color' })).toHaveTextContent('blue');
  await userEvent.type(within(step(dialog, 2)).getByRole('textbox', { name: 'Text' }), '!');
  // The mock refuses a kind it does not know, as the server does.
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(await within(dialog).findByText(/a step kind of listWorkflowKinds/)).toBeInTheDocument();
  const sent = state.workflows[0]?.definition;
  expect(sent?.steps[0]).toEqual({ id: 'later', kind: 'poll', question: 'Lunch?' });
});

test('steps move with Move up and Move down, the focus staying on the moved step', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [
      { id: 'one', kind: 'post', text: '1' },
      { id: 'two', kind: 'wait', minutes: 5 },
      { id: 'three', kind: 'post', text: '3' },
    ],
  });
  expect(within(step(dialog, 1)).getByRole('button', { name: 'Move up' })).toBeDisabled();
  expect(within(step(dialog, 3)).getByRole('button', { name: 'Move down' })).toBeDisabled();
  await userEvent.click(within(step(dialog, 1)).getByRole('button', { name: 'Move down' }));
  expect(step(dialog, 2)).toHaveTextContent(/Step 2: Post/);
  expect(within(step(dialog, 2)).getByRole('button', { name: 'Move down' })).toHaveFocus();
  expect(within(dialog).getByText('Post moved to position 2.')).toHaveRole('status');
  await userEvent.keyboard('{Enter}');
  expect(within(step(dialog, 3)).getByRole('button', { name: 'Move up' })).toHaveFocus();
  const def = await save(dialog);
  expect(def?.steps.map((s) => s.id)).toEqual(['two', 'three', 'one']);
});

test('a problem of a nested step is marked on its field', async () => {
  const dialog = await edit(checking({}));
  const branch = within(dialog).getByRole('region', { name: 'Branch 1 of 2: If it holds' });
  const text = within(branch).getByRole('textbox', { name: 'Text' });
  await waitFor(() => {
    expect(text).toHaveAccessibleDescription(/Needed\./);
  });
  expect(within(dialog).getByText('1 problem is marked on its field.')).toHaveRole('status');
});

test('the policy limits the kinds a new step may have', async () => {
  allowWorkflowStepKindsMock(['post', 'wait']);
  const dialog = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  const kind = within(dialog).getByRole('combobox', { name: 'Kind of the next step' });
  await waitFor(() => {
    expect(
      within(kind)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Post', 'Wait']);
  });
  await userEvent.selectOptions(kind, 'Wait');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add step' }));
  expect(step(dialog, 2)).toHaveTextContent('Step 2: Wait');
  expect(within(step(dialog, 2)).getByRole('textbox', { name: 'Step id' })).toHaveValue('wait');
});

test('the draft stays when the editor is mounted anew, as a turned phone does', async () => {
  const w = stored({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  resetWorkflowsMock([w]);
  const page = () => <WorkflowEditor channelId={general} workflow={w} onClose={() => {}} />;
  renderPage(page);
  await userEvent.type(await screen.findByRole('textbox', { name: 'Text' }), ' there');
  cleanup();
  renderPage(page);
  expect(await screen.findByRole('textbox', { name: 'Text' })).toHaveValue('Hi there');
});

test('a version someone wrote meanwhile is a conflict, and Reload starts from it', async () => {
  const dialog = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  bumpWorkflowMock('Greeting');
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Text' }), '!');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(
    await within(dialog).findByText(/Someone changed this workflow meanwhile/),
  ).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Reload' }));
  await waitFor(() => {
    expect(within(dialog).getByRole('textbox', { name: 'Text' })).toHaveValue('Hi');
  });
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Text' }), '?');
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({ text: 'Hi?' });
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { workflowProblemCodeValues } from '../../../api/schema.gen';
import de from '../../../i18n/locales/de.json';
import en from '../../../i18n/locales/en.json';
import es from '../../../i18n/locales/es.json';
import { http } from '../../../mocks/http';
import { server } from '../../../mocks/server';
import { matchOnly } from '../../../test/media';
import { signal } from '../../../test/requests';
import { general, renderPage } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { allowWorkflowStepKindsMock } from '../mocks/policy';
import { mockKinds } from '../mocks/validation';
import {
  bumpWorkflowMock,
  resetWorkflowsMock,
  setWorkflowsManageable,
  state,
} from '../mocks/workflowState';
import type { Workflow } from '../queries';
import { Link } from '@tanstack/react-router';

import { type Definition, useStoredWorkflow } from '../editor';
import { Builder } from './Builder';

// The builder on the mocks, whose catalog is the server's (mocks/kinds.json)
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

/** The builder of `w`, as its page shows it. */
const builder = (w: Workflow) =>
  function StoredBuilder() {
    const now = useStoredWorkflow(w.id, true).data;
    return (
      now && (
        <Builder
          channelId={general}
          workflow={now}
          back={<Link to="/" />}
          backLabel="Workflows"
          onSaved={() => undefined}
        />
      )
    );
  };

/** Opens the builder on a workflow with this definition; the trigger's
 * form is the panel's. */
async function edit(definition: Definition) {
  const w = stored(definition);
  resetWorkflowsMock([w]);
  renderPage(builder(w));
  await screen.findByRole('heading', { name: 'Then' });
  return document.body;
}

/** Saves the draft and returns the definition the server stored. */
async function save(dialog: HTMLElement) {
  const before = state.workflows[0]?.version;
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(state.workflows[0]?.version).not.toBe(before);
  });
  return state.workflows[0]?.definition;
}

/** The row of the n-th step in the list (of the first list that has one). */
const row = (page: HTMLElement, n: number) =>
  within(page).getAllByRole('group', { name: new RegExp(`^Step ${String(n)}:`) })[0] as HTMLElement;

/** Selects the n-th step and returns its form, the panel beside the list. */
function step(page: HTMLElement, n: number): HTMLElement {
  const name = new RegExp(`^Step ${String(n)}:`);
  const open = within(page).queryByRole('region', { name });
  if (open) return open;
  // The row's own button comes before those of the steps it holds.
  fireEvent.click(within(row(page, n)).getAllByRole('button', { name })[0] as HTMLElement);
  return within(page).getByRole('region', { name });
}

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
    steps: [{ id: 'note', kind: 'record', entryKind: 'question', text: 'Who are you?' }],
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
    steps: [{ id: 'sum', kind: 'agent', agentId: '', instruction: 'Welcome them.' }],
  });
  const card = step(dialog, 1);
  const place = within(card).getByRole('combobox', { name: 'Channel' });
  expect(within(place).getByRole('option', { name: 'This channel' })).toBeInTheDocument();
  await userEvent.selectOptions(place, 'Trigger: channel');
  await userEvent.selectOptions(
    within(card).getByRole('combobox', { name: 'Agent' }),
    await within(card).findByRole('option', { name: 'Release Helper' }),
  );
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({ place: '{{trigger.place}}' });
  expect(def?.steps[0]?.agentId).toMatch(/^[0-9a-f-]{36}$/);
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

/** The label row of a group of fields, as every field draws it. */
const labelOf = (group: HTMLElement) => group.querySelector('.di-field-label');

test('a list a step needs is marked as needed, as every needed field is: labels and comparisons', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [
      { id: 'p', kind: 'poll', question: 'Lunch?', options: ['Pizza', 'Sushi'] },
      { id: 'q', kind: 'ask', people: [], question: 'Ready?', actions: ['Yes'] },
      ...checking({ text: 'Nobody' }).steps,
    ],
  });
  for (const [n, name] of [
    [1, 'Options'],
    [2, 'Buttons'],
  ] as const) {
    const group = within(step(dialog, n)).getByRole('group', { name });
    expect(labelOf(group)).toHaveClass('is-required');
    for (const box of within(group).getAllByRole('textbox')) expect(box).toBeRequired();
  }
  const comparisons = within(step(dialog, 3)).getByRole('group', { name: 'Comparisons' });
  expect(labelOf(comparisons)).toHaveClass('is-required');
  const first = within(comparisons).getByRole('group', { name: 'Comparison 1' });
  expect(within(first).getByRole('combobox', { name: 'Value' })).toBeRequired();
  expect(within(first).getByRole('combobox', { name: 'Compared' })).toBeRequired();
});

test('a condition: comparisons on earlier values, its steps indented under its branches', async () => {
  const dialog = await edit(checking({ text: 'Nobody' }));
  const branch = within(dialog).getByRole('region', { name: 'Branch 1 of 2: If it holds' });
  expect(within(branch).getByRole('group', { name: 'Step 1: Post a message' })).toBeInTheDocument();
  expect(
    within(dialog).getByRole('region', { name: 'Branch 2 of 2: Otherwise' }),
  ).toBeInTheDocument();
  await userEvent.click(within(step(dialog, 1)).getByRole('button', { name: 'Add comparison' }));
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

test('a kind, a field type and a field the editor does not know are shown as they are and saved', async () => {
  // A newer server: post has a field of a type this release lacks, and
  // its updateWorkflow takes what it is sent.
  const kinds = mockKinds.map((k) =>
    k.kind === 'post' && k.role === 'step'
      ? {
          ...k,
          fields: {
            ...k.fields,
            properties: {
              ...(k.fields.properties as object),
              color: { type: 'string', 'x-field-type': 'color', 'x-order': 99 },
            },
          },
        }
      : k,
  );
  let sent: unknown;
  server.use(
    http.get('/workflow-kinds', ({ response }) => response(200).json({ items: kinds })),
    http.patch('/workflows/{workflowId}', async ({ request, response }) => {
      const change = await request.json();
      sent = change.definition;
      const w = state.workflows[0];
      if (!w) throw new Error('no workflow');
      return response(200).json({ ...w, version: w.version + 1 });
    }),
  );
  const dialog = await edit({
    trigger: member,
    steps: [
      { id: 'later', kind: 'whiteboard', title: 'Lunch?' },
      { id: 'hi', kind: 'post', text: 'Hi', color: 'blue', size: 3 },
    ],
  });
  expect(
    within(step(dialog, 1)).getByRole('region', {
      name: /whiteboard, which this release cannot edit/,
    }),
  ).toHaveTextContent('Lunch?');
  expect(within(step(dialog, 2)).getByRole('region', { name: 'color' })).toHaveTextContent('blue');
  expect(within(step(dialog, 2)).getByRole('region', { name: 'size' })).toHaveTextContent('3');
  await userEvent.type(within(step(dialog, 2)).getByRole('textbox', { name: 'Text' }), '!');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(sent).toBeDefined();
  });
  expect(sent).toEqual({
    trigger: member,
    steps: [
      { id: 'later', kind: 'whiteboard', title: 'Lunch?' },
      { id: 'hi', kind: 'post', text: 'Hi!', color: 'blue', size: 3 },
    ],
  });
});

test("a message's words and pattern, and a wait until a time of day in a time zone", async () => {
  const dialog = await edit({
    trigger: { kind: 'message', words: ['help'] },
    steps: [{ id: 'later', kind: 'wait', until: '09:00', timeZone: 'Europe/Vienna' }],
  });
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Words' }), 'urgent{Enter}');
  await userEvent.type(within(dialog).getByRole('textbox', { name: 'Pattern' }), '^bug');
  const card = step(dialog, 1);
  const [hours, minutes] = within(within(card).getByRole('group', { name: 'Until' })).getAllByRole(
    'spinbutton',
  );
  if (!hours || !minutes) throw new Error('no time segments');
  // English writes 12 hours: 5 stays in the morning 09:00 is in.
  await userEvent.click(hours);
  await userEvent.keyboard('5');
  await userEvent.click(minutes);
  await userEvent.keyboard('30');
  const zone = within(card).getByRole('combobox', { name: 'Time zone' });
  await userEvent.clear(zone);
  await userEvent.type(zone, 'Europe/Berl');
  await userEvent.click(await screen.findByRole('option', { name: 'Europe/Berlin' }));
  const def = await save(dialog);
  expect(def?.trigger).toEqual({ kind: 'message', words: ['help', 'urgent'], pattern: '^bug' });
  expect(def?.steps[0]).toEqual({
    id: 'later',
    kind: 'wait',
    until: '05:30',
    timeZone: 'Europe/Berlin',
  });
});

test("a command's name", async () => {
  const dialog = await edit({
    trigger: { kind: 'command', command: 'standup' },
    steps: [{ id: 'hi', kind: 'post', text: 'Hi' }],
  });
  const command = within(dialog).getByRole('textbox', { name: 'Command' });
  await userEvent.clear(command);
  await userEvent.type(command, 'daily');
  const def = await save(dialog);
  expect(def?.trigger).toEqual({ kind: 'command', command: 'daily' });
});

test('a webhook lets its message show under a name and icon of its own', async () => {
  const dialog = await edit({
    trigger: { kind: 'webhook' },
    steps: [{ id: 'post', kind: 'post', message: 'webhook' }],
  });
  await userEvent.click(
    within(dialog).getByRole('checkbox', { name: 'Allow a name and icon of its own' }),
  );
  const def = await save(dialog);
  expect(def?.trigger).toEqual({ kind: 'webhook', overrides: true });
});

test('a field only another scope of workflow may set is not offered', async () => {
  // A channel's agent step reads no channel beside its place: only a
  // person's own may (x-scope).
  const page = await edit({
    trigger: { kind: 'webhook' },
    steps: [{ id: 'sum', kind: 'agent', instruction: 'Sum up.' }],
  });
  expect(within(step(page, 1)).queryByText('Reads')).not.toBeInTheDocument();
  cleanup();
  // A person's own webhook posts as them, so under no name of its own.
  const own: Workflow = {
    ...stored({
      trigger: { kind: 'webhook' },
      steps: [{ id: 'sum', kind: 'agent', instruction: 'Sum up.' }],
    }),
    scope: 'person',
  };
  delete own.channelId;
  resetWorkflowsMock([own]);
  renderPage(() => (
    <Builder
      channelId={undefined}
      personal
      workflow={own}
      back={<Link to="/" />}
      backLabel="Workflows"
      onSaved={() => undefined}
    />
  ));
  await screen.findByRole('heading', { name: 'Then' });
  expect(
    screen.queryByRole('checkbox', { name: 'Allow a name and icon of its own' }),
  ).not.toBeInTheDocument();
  expect(within(step(document.body, 1)).getByText('Reads')).toBeInTheDocument();
});

test('a name another workflow of the channel has is marked on the name, and the draft stays', async () => {
  const w = stored({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  resetWorkflowsMock([w, { ...stored(w.definition), name: 'Standup' }]);
  renderPage(builder(w));
  const page = document.body;
  const name = await screen.findByRole('textbox', { name: 'Name' });
  await userEvent.type(within(step(page, 1)).getByRole('textbox', { name: 'Text' }), '!');
  await userEvent.clear(name);
  await userEvent.type(name, 'Standup');
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(name).toHaveAccessibleDescription('Another workflow of this channel has this name.');
  });
  expect(screen.queryByRole('button', { name: 'Reload' })).not.toBeInTheDocument();
  expect(within(step(page, 1)).getByRole('textbox', { name: 'Text' })).toHaveValue('Hi!');
  await userEvent.type(name, ' daily');
  const def = await save(page);
  expect(def?.steps[0]).toMatchObject({ text: 'Hi!' });
});

test('a rename alone keeps the version and the owner; changed steps say saving takes it over', async () => {
  const page = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  const takesOver = /Saving the changed steps makes you this workflow's owner/;
  const saveVersion = screen.getByRole('button', { name: 'Save version' });
  expect(saveVersion).toBeDisabled();
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' daily');
  expect(screen.queryByText(takesOver)).not.toBeInTheDocument();
  await userEvent.click(saveVersion);
  await waitFor(() => {
    expect(state.workflows[0]?.name).toBe('Greeting daily');
  });
  expect(state.workflows[0]).toMatchObject({ version: 1 });
  expect(state.workflows[0]?.ownerId).toBeUndefined();
  cleanup();
  const again = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  await userEvent.type(within(step(again, 1)).getByRole('textbox', { name: 'Text' }), '!');
  expect(screen.getByText(takesOver)).toBeInTheDocument();
  expect(
    screen.getByText('Your changes are a draft until you save a version.'),
  ).toBeInTheDocument();
  await save(again);
  expect(state.workflows[0]?.ownerId).toBeDefined();
  expect(await screen.findByText('Version 2 saved.')).toHaveRole('status');
  expect(page).toBe(again);
});

test('every problem code has a text in every language', () => {
  for (const [lang, texts] of Object.entries({ en, de, es })) {
    const known = (texts as { workflows: { problem: Record<string, unknown> } }).workflows.problem;
    const missing = workflowProblemCodeValues.filter((c) => typeof known[c] !== 'string');
    expect(missing, lang).toEqual([]);
  }
});

test('steps move with Move up and Move down, the focus staying on the moved step', async () => {
  const page = await edit({
    trigger: member,
    steps: [
      { id: 'one', kind: 'post', text: '1' },
      { id: 'two', kind: 'wait', minutes: 5 },
      { id: 'three', kind: 'post', text: '3' },
    ],
  });
  expect(within(row(page, 1)).getByRole('button', { name: 'Move up' })).toBeDisabled();
  expect(within(row(page, 3)).getByRole('button', { name: 'Move down' })).toBeDisabled();
  // A row is its step's: it moves with it, and the selection goes along.
  step(page, 1);
  const first = row(page, 1);
  await userEvent.click(within(first).getByRole('button', { name: 'Move down' }));
  expect(row(page, 2)).toBe(first);
  expect(row(page, 2)).toHaveTextContent(/Step 2: Post a message/);
  expect(screen.getByRole('region', { name: 'Step 2: Post a message' })).toBeInTheDocument();
  expect(within(row(page, 2)).getByRole('button', { name: 'Move down' })).toHaveFocus();
  expect(screen.getByText('Post a message moved to position 2.')).toHaveRole('status');
  await userEvent.keyboard('{Enter}');
  expect(within(row(page, 3)).getByRole('button', { name: 'Move up' })).toHaveFocus();
  const def = await save(page);
  expect(def?.steps.map((s) => s.id)).toEqual(['two', 'three', 'one']);
});

test('a problem of a nested step is marked on its row and on its field', async () => {
  const page = await edit(checking({}));
  const branch = screen.getByRole('region', { name: 'Branch 1 of 2: If it holds' });
  const nested = within(branch).getByRole('group', { name: 'Step 1: Post a message' });
  expect(await within(nested).findByText('Has problems')).toBeInTheDocument();
  await userEvent.click(within(nested).getByRole('button', { name: 'Step 1: Post a message' }));
  const text = within(screen.getByRole('region', { name: 'Step 1: Post a message' })).getByRole(
    'textbox',
    {
      name: 'Text',
    },
  );
  expect(text).toHaveAccessibleDescription(/Needed\./);
  expect(within(page).getByText('1 problem is marked on its field.')).toHaveRole('status');
});

test('"Add step" at a drop point offers the kinds the policy allows', async () => {
  allowWorkflowStepKindsMock(['post', 'wait']);
  const page = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  await userEvent.click(screen.getByRole('button', { name: 'Add step before step 1' }));
  const dialog = await screen.findByRole('dialog', { name: 'Add step' });
  const kind = within(dialog).getByRole('combobox', { name: 'Kind of the next step' });
  await waitFor(() => {
    expect(
      within(kind)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Post a message', 'Wait']);
  });
  await userEvent.selectOptions(kind, 'Wait');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add step' }));
  const form = screen.getByRole('region', { name: 'Step 1: Wait' });
  expect(within(form).getByRole('textbox', { name: 'Step id' })).toHaveValue('wait');
  expect(row(page, 2)).toHaveTextContent('Step 2: Post a message');
});

test('a step moves to a branch without dragging, and a parallel step gets its branches', async () => {
  const page = await edit({
    trigger: member,
    steps: [
      { id: 'hi', kind: 'post', text: 'Hi' },
      { id: 'fork', kind: 'parallel', branches: [{ steps: [] }, { steps: [] }] },
    ],
  });
  const fork = row(page, 2);
  expect(within(fork).getByRole('region', { name: 'Branch 2 of 2' })).toBeInTheDocument();
  // Its form adds a branch, which a status line says.
  await userEvent.click(within(step(page, 2)).getByRole('button', { name: 'Add branch' }));
  expect(within(fork).getByRole('region', { name: 'Branch 3 of 3' })).toBeInTheDocument();
  expect(screen.getByText('Branch 3 added')).toBeInTheDocument();
  await userEvent.click(within(row(page, 1)).getByRole('button', { name: 'Move to branch' }));
  const dialog = await screen.findByRole('dialog', { name: 'Move Post a message to a branch' });
  await userEvent.selectOptions(
    within(dialog).getByRole('combobox', { name: 'Branch' }),
    'Run branches side by side fork › Branch 2 of 3',
  );
  await userEvent.click(within(dialog).getByRole('button', { name: 'Move' }));
  expect(screen.getByRole('region', { name: 'Step 1: Post a message' })).toBeInTheDocument();
  const second = within(row(page, 1)).getByRole('region', { name: 'Branch 2 of 3' });
  expect(within(second).getByRole('group', { name: 'Step 1: Post a message' })).toBeInTheDocument();
  const def = await save(page);
  expect(def?.steps).toEqual([
    {
      id: 'fork',
      kind: 'parallel',
      branches: [{ steps: [] }, { steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] }, { steps: [] }],
    },
  ]);
});

test('the draft stays when the builder is mounted anew, as a turned phone does', async () => {
  const w = stored({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  resetWorkflowsMock([w]);
  renderPage(builder(w));
  await screen.findByRole('heading', { name: 'Then' });
  await userEvent.type(
    within(step(document.body, 1)).getByRole('textbox', { name: 'Text' }),
    ' there',
  );
  cleanup();
  renderPage(builder(w));
  await screen.findByRole('heading', { name: 'Then' });
  expect(within(step(document.body, 1)).getByRole('textbox', { name: 'Text' })).toHaveValue(
    'Hi there',
  );
});

test('a version someone wrote meanwhile is a conflict, and Reload starts from it', async () => {
  const page = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  bumpWorkflowMock('Greeting');
  await userEvent.type(within(step(page, 1)).getByRole('textbox', { name: 'Text' }), '!');
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  expect(await screen.findByText(/Someone changed this workflow meanwhile/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Reload' }));
  await waitFor(() => {
    expect(within(step(page, 1)).getByRole('textbox', { name: 'Text' })).toHaveValue('Hi');
  });
  await userEvent.type(within(step(page, 1)).getByRole('textbox', { name: 'Text' }), '?');
  const def = await save(page);
  expect(def?.steps[0]).toMatchObject({ text: 'Hi?' });
});

test('the graph beside the list selects and adds as the list does', async () => {
  // jsdom lays nothing out; the graph draws once it has a width.
  const rect = vi
    .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
    .mockReturnValue(new DOMRect(0, 0, 800, 560));
  const page = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  const graph = within(page).getByRole('group', { name: 'Graph of the workflow' });
  await userEvent.click(within(graph).getByRole('button', { name: /^hi/ }));
  expect(screen.getByRole('region', { name: 'Step 1: Post a message' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Add Wait at the end' }));
  expect(within(page).getByRole('group', { name: 'Step 2: Wait' })).toBeInTheDocument();
  expect(screen.getByRole('region', { name: 'Step 2: Wait' })).toBeInTheDocument();
  rect.mockRestore();
});

test('who may not manage the workflow reads it and saves nothing', async () => {
  const w = stored({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  resetWorkflowsMock([w]);
  setWorkflowsManageable(false);
  renderPage(builder(w));
  expect(await screen.findByText(/only the people who manage it can save/)).toBeInTheDocument();
  await userEvent.type(within(step(document.body, 1)).getByRole('textbox', { name: 'Text' }), '!');
  expect(screen.getByRole('button', { name: 'Save version' })).toBeDisabled();
});

test('what is changed while a version is saved stays a draft of the saved version', async () => {
  const held = signal();
  onTestFinished(held.done);
  const page = await edit({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  server.use(
    http.patch('/workflows/{workflowId}', async () => {
      await held.when;
      return undefined;
    }),
  );
  const text = () => within(step(page, 1)).getByRole('textbox', { name: 'Text' });
  await userEvent.type(text(), '!');
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await userEvent.type(text(), '?');
  held.done();
  expect(await screen.findByText('Version 2 saved.')).toBeInTheDocument();
  expect(state.workflows[0]?.definition.steps[0]).toMatchObject({ text: 'Hi!' });
  expect(text()).toHaveValue('Hi!?');
  // The rest is saved on the version just written, without a conflict.
  const def = await save(page);
  expect(def?.steps[0]).toMatchObject({ text: 'Hi!?' });
});

test('leaving while a version is saved leaves no draft of it behind', async () => {
  const held = signal();
  onTestFinished(held.done);
  const w = stored({ trigger: member, steps: [{ id: 'hi', kind: 'post', text: 'Hi' }] });
  resetWorkflowsMock([w]);
  renderPage(builder(w));
  await screen.findByRole('heading', { name: 'Then' });
  server.use(
    http.patch('/workflows/{workflowId}', async () => {
      await held.when;
      return undefined;
    }),
  );
  await userEvent.type(
    within(step(document.body, 1)).getByRole('textbox', { name: 'Text' }),
    ' there',
  );
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  cleanup();
  held.done();
  await waitFor(() => {
    expect(state.workflows[0]?.version).toBe(2);
  });
  const now = state.workflows[0];
  if (!now) throw new Error('no workflow');
  renderPage(builder(now));
  await screen.findByRole('heading', { name: 'Then' });
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Save version' })).toBeDisabled();
  });
});

test("a call's body: a removed field's name is free again, and typing past a name loses nothing", async () => {
  const page = await edit({
    trigger: member,
    steps: [
      { id: 'c', kind: 'call', url: 'https://example.org/hook', fields: { name: 'Ada', b: 'x' } },
    ],
  });
  const form = within(step(page, 1));
  const name = (n: number) => form.getByRole('textbox', { name: `Name of field ${String(n)}` });
  const value = (n: number) => form.getByRole('textbox', { name: `Value of field ${String(n)}` });
  await userEvent.clear(name(2));
  await userEvent.type(name(2), 'name');
  expect(name(2)).toHaveAccessibleDescription(/has this name already/);
  expect(value(1)).toHaveValue('Ada');
  expect(value(2)).toHaveValue('x');
  await userEvent.type(name(2), '2');
  const add = form.getByRole('button', { name: /^Add/ });
  await userEvent.click(add);
  await userEvent.type(value(3), 'three');
  await userEvent.click(form.getAllByRole('button', { name: 'Remove name' })[0] as HTMLElement);
  await userEvent.click(add);
  await userEvent.type(value(3), 'four');
  const def = await save(page);
  expect(def?.steps[0]).toMatchObject({ fields: { name2: 'x', field3: 'three', field4: 'four' } });
});

test("on a phone a step's open form stays when the phone is turned, and closes into the panel", async () => {
  const turn = matchOnly('(max-width: 720px)');
  const page = await edit({ trigger: member, steps: [{ id: 'c', kind: 'call', url: '' }] });
  await userEvent.click(within(row(page, 1)).getByRole('button', { name: /^Step 1:/ }));
  const form = await screen.findByRole('dialog', { name: /^Step 1:/ });
  turn();
  expect(form).toBeInTheDocument();
  await userEvent.click(within(form).getByRole('button', { name: 'Close' }));
  expect(await screen.findByRole('region', { name: /^Step 1:/ })).toBeInTheDocument();
});

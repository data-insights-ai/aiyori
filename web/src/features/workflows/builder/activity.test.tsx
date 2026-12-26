// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Link } from '@tanstack/react-router';

import { general, renderPage } from '../../chat/testing';
import type { Definition } from '../editor';
import { resetWorkflowsMock, state } from '../mocks/workflowState';
import type { Workflow } from '../queries';
import { Builder } from './Builder';

// The kinds that wait on people's activity and on other workflows: what
// their fields offer, on the mocks, whose catalog is the server's.

function stored(name: string, definition: Definition): Workflow {
  return {
    id: crypto.randomUUID(),
    scope: 'channel',
    channelId: general,
    name,
    enabled: true,
    version: 1,
    definition,
    autonomy: 'act',
    manageable: true,
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  };
}

async function edit(definition: Definition, ...others: Workflow[]) {
  const w = stored('Edited', definition);
  resetWorkflowsMock([w, ...others]);
  renderPage(() => (
    <Builder
      channelId={general}
      workflow={w}
      back={<Link to="/" />}
      backLabel="Workflows"
      onSaved={() => undefined}
    />
  ));
  await screen.findByRole('heading', { name: 'Then' });
}

/** Opens the form of the step with this title in the list. */
function open(name: RegExp): HTMLElement {
  fireEvent.click(screen.getAllByRole('button', { name })[0] as HTMLElement);
  return screen.getByRole('region', { name });
}

async function save(): Promise<Definition | undefined> {
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(state.workflows[0]?.version).toBe(2);
  });
  return state.workflows[0]?.definition;
}

const command = (name: string): Definition => ({
  trigger: { kind: 'command', command: name },
  steps: [{ id: 'say', kind: 'post', text: 'Hi' }],
});

test('a repeat step lists the steps of its round and stops at the button of an earlier message', async () => {
  await edit({
    trigger: { kind: 'schedule', everyMinutes: 1440 },
    steps: [
      { id: 'ask', kind: 'post', text: 'Backup changed?', buttons: ['Done'] },
      {
        id: 'again',
        kind: 'repeat',
        everyMinutes: 60,
        do: [{ id: 'nag', kind: 'post', text: 'Still open' }],
      },
    ],
  });
  const round = screen.getByRole('region', { name: 'Steps of a round' });
  expect(within(round).getByRole('button', { name: /^Step 1:/ })).toBeInTheDocument();
  const form = open(/^Step 2: Repeat steps/);
  await userEvent.selectOptions(
    within(form).getByRole('combobox', { name: 'Until a button is pressed on' }),
    'Step ask: message',
  );
  const saved = await save();
  expect(saved?.steps[1]).toMatchObject({ untilPressed: '{{steps.ask.message}}' });
});

test('a connector step takes a connector of the catalog, a tool and its inputs', async () => {
  await edit({
    trigger: { kind: 'schedule', everyMinutes: 1440 },
    steps: [{ id: 'c', kind: 'connector', tool: 'search', input: { q: 'open' } }],
  });
  const form = open(/^Step 1: Use a connector/);
  const connector = within(form).getByRole('combobox', { name: 'Connector' });
  const offered = await within(connector).findAllByRole('option');
  await waitFor(() => {
    expect(within(connector).getAllByRole('option').length).toBeGreaterThan(1);
  });
  // A built-in connector is a person's: a channel's workflow has none.
  expect(within(connector).queryByRole('option', { name: /Google/ })).not.toBeInTheDocument();
  expect(offered[0]).toHaveTextContent('Choose');
  const chosen = within(connector).getAllByRole<HTMLOptionElement>('option')[1];
  await userEvent.selectOptions(connector, chosen?.value ?? '');
  await userEvent.type(within(form).getByRole('textbox', { name: 'Tool' }), '_all');
  const saved = await save();
  expect(saved?.steps[0]).toEqual({
    id: 'c',
    kind: 'connector',
    connectorId: chosen?.value,
    tool: 'search_all',
    input: { q: 'open' },
  });
});

test('a start step offers the workflows here that a command starts, never the edited one', async () => {
  const target = stored('Escalate', command('escalate'));
  await edit(
    { ...command('own'), steps: [{ id: 'go', kind: 'start' }] },
    target,
    stored('Nightly', { ...command('x'), trigger: { kind: 'schedule', everyMinutes: 60 } }),
  );
  const form = open(/^Step 1: Start another workflow/);
  const field = within(form).getByRole('combobox', { name: 'Workflow' });
  await within(field).findByRole('option', { name: 'Escalate' });
  expect(
    within(field)
      .getAllByRole('option')
      .map((o) => o.textContent),
  ).toEqual(['Choose …', 'Escalate']);
  await userEvent.selectOptions(field, 'Escalate');
  const saved = await save();
  expect(saved?.steps[0]).toMatchObject({ workflowId: target.id });
});

test("a step's text names the answers to a form's questions by their question", async () => {
  await edit({
    trigger: {
      kind: 'form',
      text: 'Days off',
      buttons: ['Send'],
      questions: { day: 'Which day?' },
    },
    steps: [{ id: 'say', kind: 'post', text: 'On ' }],
  });
  const text = within(open(/^Step 1:/)).getByRole('textbox', { name: 'Text' });
  await userEvent.type(text, '{{{{');
  const values = await screen.findByRole('listbox', { name: /Values of the trigger/ });
  await userEvent.click(within(values).getByRole('option', { name: /Trigger: Which day\?/ }));
  expect(text).toHaveValue('On {{trigger.values.day}}');
});

test('a step that writes to who started the run holds a text and needs a person who starts it', async () => {
  const tell = [{ id: 'say', kind: 'tell', text: 'Hi' }];
  await edit({ trigger: { kind: 'command', command: 'who' }, steps: tell });
  const form = open(/^Step 1: Write to who started it/);
  expect(within(form).queryByLabelText('Channel')).not.toBeInTheDocument();
  await userEvent.type(within(form).getByRole('textbox', { name: 'Text' }), '!');
  expect((await save())?.steps).toEqual([{ id: 'say', kind: 'tell', text: 'Hi!' }]);
  cleanup();
  await edit({ trigger: { kind: 'schedule', everyMinutes: 60 }, steps: tell });
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  open(/^Step 1: Write to who started it/);
  expect(await screen.findByText(/no person starts this workflow/)).toBeInTheDocument();
});

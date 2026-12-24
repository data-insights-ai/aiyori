// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Link, Outlet } from '@tanstack/react-router';

import { mockRealtime } from '../../../mocks/realtime';
import { useTopic } from '../../../realtime/useTopic';
import { me } from '../../chat/mocks/chatState';
import { chatPages, general, renderChat, renderPage } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { WaitingForYou } from '../../notify/inbox/WaitingForYou';
import { useStoredWorkflow } from '../editor';
import { asDraftMock } from '../mocks/drafts';
import { bumpWorkflowMock, resetWorkflowsMock, state } from '../mocks/workflowState';
import { OwnWorkflows } from '../own';
import type { Workflow } from '../queries';
import { Builder } from './Builder';

// A workflow an assistant proposed to Ada, as its builder shows it.

const hook = 'https://hooks.example.org/in';

/** The draft in the mock: it calls an address a tool's result named. */
function proposed(): Workflow {
  const [ada, other] = mockAccounts();
  const draft = asDraftMock(
    {
      id: crypto.randomUUID(),
      scope: 'person',
      ...(ada ? { ownerId: ada.id } : {}),
      name: 'Ticket hook',
      enabled: false,
      version: 1,
      definition: {
        trigger: { kind: 'schedule', everyMinutes: 60 },
        steps: [
          { id: 'call', kind: 'call', url: hook },
          { id: 'say', kind: 'post', place: general, text: 'Tickets are in.' },
        ],
      },
      autonomy: 'act',
      manageable: true,
      createdAt: '2026-12-14T09:00:00Z',
      updatedAt: '2026-12-14T09:00:00Z',
    },
    other?.id ?? '',
    [{ value: hook, paths: ['/definition/steps/0/url'], from: [{ kind: 'toolResult' }] }],
  );
  resetWorkflowsMock([draft]);
  return draft;
}

/** A draft that starts a workflow of the channel, fills a data set, names a
 * person in its text and acts where no place says so. */
function reaching(): { draft: Workflow; started: Workflow } {
  const [ada, other] = mockAccounts();
  const base = {
    scope: 'channel' as const,
    channelId: general,
    ...(ada ? { ownerId: ada.id } : {}),
    enabled: false,
    version: 1,
    autonomy: 'act' as const,
    manageable: true,
    createdAt: '2026-12-14T09:00:00Z',
    updatedAt: '2026-12-14T09:00:00Z',
  };
  const started: Workflow = {
    ...base,
    id: crypto.randomUUID(),
    name: 'Escalate',
    definition: {
      trigger: { kind: 'command', command: 'escalate' },
      steps: [{ id: 'say', kind: 'post', text: 'Escalated.' }],
    },
  };
  const mention = `<@${other?.id ?? ''}>`;
  const draft = asDraftMock(
    {
      ...base,
      id: crypto.randomUUID(),
      name: 'Nightly',
      definition: {
        trigger: { kind: 'schedule', everyMinutes: 60 },
        steps: [
          { id: 'start', kind: 'start', workflowId: started.id },
          { id: 'say', kind: 'post', text: `Look here, ${mention}` },
        ],
      },
    },
    other?.id ?? '',
    [
      { value: `workflow:${started.id}`, paths: ['/definition/steps/0/workflowId'], from: [] },
      { value: mention, paths: ['/definition/steps/1/text'], from: [{ kind: 'file' }] },
      { value: `<#${general}>`, paths: ['/channelId'], from: [] },
    ],
  );
  resetWorkflowsMock([draft, started]);
  return { draft, started };
}

/** A draft of a form whose answers a document keeps, and of a call that a
 * repeat makes again. */
function holding(): Workflow {
  const { draft } = reaching();
  const foreign = (value: string, path: string) => ({ value, paths: [path], from: [] });
  const next: Workflow = {
    ...draft,
    definition: {
      trigger: { kind: 'form', place: general, text: 'Who is on call?', buttons: ['Send'] },
      steps: [
        { id: 'new', kind: 'document', write: 'create', title: 'On call', text: 'Names' },
        {
          id: 'again',
          kind: 'repeat',
          everyMinutes: 60,
          do: [
            {
              id: 'call',
              kind: 'connector',
              connectorId: crypto.randomUUID(),
              tool: 'send',
              input: { to: 'C0123ABC' },
            },
            {
              id: 'note',
              kind: 'document',
              write: 'append',
              document: '{{steps.new.document}}',
              text: 'See https://elsewhere.example/x',
            },
          ],
        },
      ],
    },
  };
  if (next.proposal)
    next.proposal.foreignInput = [
      foreign('C0123ABC', '/definition/steps/1/do/0/input/to'),
      foreign('https://elsewhere.example/x', '/definition/steps/1/do/1/text'),
      foreign(`<#${general}>`, '/channelId'),
    ];
  resetWorkflowsMock([next]);
  return next;
}

/** The builder of the workflow as it is stored, as its page shows it. */
function Stored({ id }: { id: string }) {
  const w = useStoredWorkflow(id, true).data;
  if (!w) return null;
  return (
    <Builder
      channelId={w.channelId}
      personal={w.scope === 'person'}
      workflow={w}
      back={<Link to="/" />}
      backLabel="Workflows"
      onSaved={() => undefined}
    />
  );
}

async function open(w: Workflow) {
  renderPage(() => <Stored id={w.id} />);
  return screen.findByRole('region', { name: 'Proposed workflow' });
}

test('a proposed workflow shows who proposed it, what each step reaches and what its person did not write', async () => {
  const panel = await open(proposed());
  const name = mockAccounts()[1]?.displayName ?? '';
  expect(await within(panel).findByText(new RegExp(`Proposed by ${name}`))).toBeInTheDocument();
  const foreign = within(panel).getByRole('region', {
    name: 'Links, mentions and targets you did not write',
  });
  expect(within(foreign).getByText(hook)).toBeInTheDocument();
  const call = within(panel).getByRole('region', { name: /^Step 1:/ });
  expect(within(call).getByText(hook)).toBeInTheDocument();
  expect(within(call).getByText('Not written by you')).toBeInTheDocument();
  const post = within(panel).getByRole('region', { name: /^Step 2:/ });
  expect(await within(post).findByText(/general/)).toBeInTheDocument();
  expect(within(post).queryByText('Not written by you')).not.toBeInTheDocument();
  // An address nobody here wrote is text, never a link to follow.
  expect(within(panel).queryByRole('link', { name: hook })).not.toBeInTheDocument();
});

test('what a step reaches stands there by name', async () => {
  const { draft, started } = reaching();
  const name = mockAccounts()[1]?.displayName ?? '';
  const panel = await open(draft);
  const start = within(panel).getByRole('region', { name: /^Step 1:/ });
  expect(await within(start).findByText(started.name)).toBeInTheDocument();
  const post = within(panel).getByRole('region', { name: /^Step 2:/ });
  expect(await within(post).findByText(`@${name}`)).toBeInTheDocument();
  expect(await within(post).findByText(/general.*the workflow's own channel/)).toBeInTheDocument();
  // Its text and the channel it acts in without naming one.
  expect(within(post).getAllByText('Not written by you')).toHaveLength(2);
  const foreign = within(panel).getByRole('region', {
    name: 'Links, mentions and targets you did not write',
  });
  expect(await within(foreign).findByText(started.name)).toBeInTheDocument();
  expect(within(foreign).getByText(`@${name}`)).toBeInTheDocument();
  expect(within(panel).queryByText(/also confirms the calls/)).not.toBeInTheDocument();
});

test('forms, documents and what a repeat holds stand there with their marks', async () => {
  const panel = await open(holding());
  const part = (name: RegExp) => within(panel).getByRole('region', { name });
  const form = part(/^Starts:/);
  expect(within(form).getByText('Who is on call?')).toBeInTheDocument();
  expect(within(form).getByText('Send')).toBeInTheDocument();
  expect(within(part(/^Step 1:/)).getByText('On call')).toBeInTheDocument();
  expect(within(part(/^Step 2:/)).queryByText(/^In step/)).not.toBeInTheDocument();
  const call = part(/^Step 3:/);
  expect(within(call).getByText('In step 2: Steps of a round')).toBeInTheDocument();
  expect(within(call).getByText('to: C0123ABC')).toBeInTheDocument();
  // Its input, and the channel it asks in.
  expect(within(call).getAllByText('Not written by you')).toHaveLength(2);
  const note = part(/^Step 4:/);
  expect(within(note).getByText('{{steps.new.document}}')).toBeInTheDocument();
  // The document it was given lies where it lies, not in the own channel.
  expect(within(note).queryByText(/the workflow's own channel/)).not.toBeInTheDocument();
  expect(within(note).getAllByText('Not written by you')).toHaveLength(1);
  expect(within(panel).getByText(/also confirms the calls/)).toBeInTheDocument();
});

test('enabling says it confirms the calls, and no mark stands on a step moved since', async () => {
  const panel = await open(proposed());
  expect(within(panel).getByText(/also confirms the calls/)).toBeInTheDocument();
  expect(within(panel).getByText('Not written by you')).toBeInTheDocument();
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' daily');
  expect(within(panel).queryByText('Not written by you')).not.toBeInTheDocument();
});

test('its person enables it, once their changes are saved', async () => {
  const panel = await open(proposed());
  const enable = within(panel).getByRole('button', { name: 'Enable workflow' });
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), ' daily');
  expect(enable).toBeDisabled();
  await userEvent.click(screen.getByRole('button', { name: 'Save version' }));
  await waitFor(() => {
    expect(state.workflows[0]?.name).toBe('Ticket hook daily');
  });
  expect(state.workflows[0]).toMatchObject({ enabled: false });
  await waitFor(() => {
    expect(enable).toBeEnabled();
  });
  await userEvent.click(enable);
  await waitFor(() => {
    expect(state.workflows[0]).toMatchObject({ enabled: true, version: 1 });
  });
  expect(state.workflows[0]?.proposal).toBeUndefined();
});

function MyTopic() {
  useTopic(`user:${me()}`);
  return null;
}

test('what others save after it was enabled is shown, not the version enabled', async () => {
  const w = proposed();
  const router = renderChat(
    '/',
    [
      { path: '/', component: () => <Stored id={w.id} /> },
      { path: '/settings/workflows', component: () => null },
    ],
    () => (
      <>
        <MyTopic />
        <Outlet />
      </>
    ),
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Enable workflow' }));
  // It leads to the workflow's record.
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings/workflows');
  });
  act(() => {
    Object.assign(state.workflows[0] ?? {}, { name: 'Ticket hook hourly', version: 2 });
    mockRealtime.emit(`user:${me()}`, { type: 'workflow.changed', workflowId: w.id });
  });
  await act(() => router.navigate({ to: '/' }));
  await waitFor(() => {
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('Ticket hook hourly');
  });
});

test('one changed since the page read it is not enabled unseen', async () => {
  const panel = await open(proposed());
  act(() => {
    bumpWorkflowMock('Ticket hook');
  });
  await userEvent.click(within(panel).getByRole('button', { name: 'Enable workflow' }));
  expect(await within(panel).findByText(/The workflow changed since you opened it/)).toBeVisible();
  expect(state.workflows[0]).toMatchObject({ enabled: false });
});

test('its person deletes it', async () => {
  await open(proposed());
  await userEvent.click(screen.getByRole('button', { name: 'Delete proposal' }));
  const dialog = await screen.findByRole('dialog', { name: /Delete the proposed workflow/ });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete proposal' }));
  await waitFor(() => {
    expect(state.workflows).toHaveLength(0);
  });
});

test('it stands in the lists as proposed and waits for its person', async () => {
  const draft = proposed();
  renderChat(`/channels/${general}`, chatPages, () => (
    <>
      <OwnWorkflows />
      <WaitingForYou />
    </>
  ));
  const list = await screen.findByRole('region', { name: 'Workflows' });
  expect(await within(list).findByText('Proposed')).toBeInTheDocument();
  const item = await screen.findByRole('region', {
    name: 'Ticket hook waits for you to check it',
  });
  const by = mockAccounts()[1]?.displayName ?? '';
  expect(await within(item).findByText(new RegExp(`^Proposed by ${by}`))).toBeInTheDocument();
  expect(within(item).getByRole('link', { name: 'Open the workflow to check it' })).toHaveAttribute(
    'href',
    `/workflows/${draft.id}`,
  );
});

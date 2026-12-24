// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { newestIn, state as chat } from '../../chat/mocks/chatState';
import { mockLabelId } from '../../chat/mocks/labels';
import { mockAccounts } from '../../identity/mocks/identity';

type Workflow = components['schemas']['Workflow'];
type WorkflowRun = components['schemas']['WorkflowRun'];

// #general's workflows: a standup on a schedule with a run that went
// through and one that failed, a welcome with a condition the engine paused
// after failed runs, and a command anyone there starts; and the admins'
// workspace workflow on the label customer, which a channel with it lists,
// paused in #general alone; and Ada's own digest, beside another person's
// own.

const at = (minutes: number) => new Date(Date.UTC(2026, 11, 14, 9, minutes)).toISOString();

/** A workflow of the seed: where it is and whose, its name and steps. */
function workflow(
  place: Partial<Workflow>,
  name: string,
  definition: Workflow['definition'],
): Workflow {
  return {
    id: crypto.randomUUID(),
    scope: 'channel',
    name,
    enabled: true,
    version: 1,
    definition,
    autonomy: 'act',
    manageable: true,
    createdAt: at(0),
    updatedAt: at(0),
    ...place,
  };
}

/** The standup's runs, oldest first as the mock keeps them. */
function standupRuns(w: Workflow, message: string): WorkflowRun[] {
  const channelId = w.channelId ?? '';
  const base = { workflowId: w.id, version: 1, channelId, trigger: 'schedule' };
  const [failed, succeeded]: [WorkflowRun, WorkflowRun] = [
    {
      ...base,
      id: crypto.randomUUID(),
      state: 'failed',
      error: 'stepFailed',
      steps: [
        {
          path: '/steps/0',
          stepId: 'ask',
          kind: 'ask',
          state: 'failed',
          error: 'stepFailed',
          startedAt: at(60),
          endedAt: at(61),
        },
      ],
      data: { 'trigger.place': channelId },
      costUsd: 0,
      createdAt: at(60),
      updatedAt: at(61),
      endedAt: at(61),
    },
    {
      ...base,
      id: crypto.randomUUID(),
      state: 'succeeded',
      steps: [
        {
          path: '/steps/0',
          stepId: 'ask',
          kind: 'ask',
          state: 'succeeded',
          ...(message ? { messageId: message } : {}),
          startedAt: at(1),
          endedAt: at(20),
        },
        {
          path: '/steps/1',
          stepId: 'sum',
          kind: 'agent',
          state: 'succeeded',
          startedAt: at(20),
          endedAt: at(21),
        },
      ],
      data: { 'trigger.place': channelId },
      costUsd: 0.0123,
      createdAt: at(1),
      updatedAt: at(21),
      endedAt: at(21),
    },
  ];
  return [succeeded, failed];
}

/** The welcome's last run: the condition did not hold, and the post in its
 * other branch failed. */
function welcomeRun(w: Workflow): WorkflowRun {
  return {
    id: crypto.randomUUID(),
    workflowId: w.id,
    version: 1,
    ...(w.channelId ? { channelId: w.channelId } : {}),
    trigger: 'member',
    state: 'failed',
    error: 'stepFailed',
    steps: [
      {
        path: '/steps/0',
        stepId: 'topic',
        kind: 'condition',
        state: 'succeeded',
        startedAt: at(89),
        endedAt: at(89),
      },
      {
        path: '/steps/0/otherwise/0',
        stepId: 'hi',
        kind: 'post',
        state: 'failed',
        error: 'stepFailed',
        startedAt: at(89),
        endedAt: at(90),
      },
    ],
    costUsd: 0,
    createdAt: at(89),
    updatedAt: at(90),
    endedAt: at(90),
  };
}

/** An order that waits for its owner's yes, whose question names no value:
 * its data set is not for everyone in the channel. */
function orderRun(w: Workflow, message: string): WorkflowRun {
  return {
    id: crypto.randomUUID(),
    workflowId: w.id,
    version: 1,
    ...(w.channelId ? { channelId: w.channelId } : {}),
    trigger: 'webhook',
    state: 'waiting',
    waitUntil: at(7 * 24 * 60),
    steps: [
      {
        path: '/steps/0',
        stepId: 'order',
        kind: 'connector',
        state: 'running',
        call: {
          tool: 'create_order',
          input: JSON.stringify({ item: 'Laptop', amount: '12', limit: '48000 EUR' }, null, 2),
          recipients: ['orders@supplier.example'],
          ...(message ? { messageId: message } : {}),
        },
        startedAt: at(95),
      },
    ],
    data: { 'trigger.body.limit': '48000 EUR' },
    costUsd: 0,
    createdAt: at(95),
    updatedAt: at(95),
  };
}

/** #engineering's: its webhooks, which the upgrade copied (the incoming
 * "Deploy bot", whose messages may name themselves, and the outgoing "CI"),
 * and an order whose call waits for a yes. */
function engineeringWorkflows(place: Partial<Workflow>): {
  workflows: Workflow[];
  runs: WorkflowRun[];
} {
  const engineering = chat.channels.find((c) => c.name === 'engineering');
  if (!engineering) return { workflows: [], runs: [] };
  const here = { ...place, channelId: engineering.id };
  const order = workflow(here, 'Order hardware', {
    trigger: { kind: 'webhook' },
    steps: [
      {
        id: 'order',
        kind: 'connector',
        connectorId: crypto.randomUUID(),
        tool: 'create_order',
        input: { item: 'Laptop', amount: '12', limit: '{{trigger.body.limit}}' },
      },
    ],
  });
  return {
    workflows: [
      workflow(here, 'Deploy bot', {
        trigger: { kind: 'webhook', overrides: true },
        steps: [{ id: 'post', kind: 'post', message: 'webhook', thread: 'none' }],
      }),
      workflow(here, 'CI', {
        trigger: { kind: 'message', words: ['deploy'] },
        steps: [{ id: 'call', kind: 'call', url: 'https://ci.example.org/hook', body: 'event' }],
      }),
      order,
    ],
    runs: [orderRun(order, newestIn(engineering.id))],
  };
}

/** The seed, in #general when chat's mock has it. */
export function seedWorkflows(): { workflows: Workflow[]; runs: WorkflowRun[] } {
  const general = chat.channels.find((c) => c.name === 'general');
  if (!general) return { workflows: [], runs: [] };
  const owner = mockAccounts()[0]?.id;
  const place = { channelId: general.id, ...(owner ? { ownerId: owner } : {}) };
  const standup = workflow(place, 'Daily standup', {
    trigger: { kind: 'schedule', everyMinutes: 1440 },
    steps: [
      { id: 'ask', kind: 'ask', question: 'What are you working on today?', actions: ['Done'] },
      { id: 'sum', kind: 'agent', instruction: 'Sum up the answers.' },
    ],
  });
  const welcome = workflow(
    { ...place, enabled: false, pausedReason: 'failures', updatedAt: at(90) },
    'Welcome new members',
    {
      trigger: { kind: 'member' },
      steps: [
        {
          id: 'topic',
          kind: 'condition',
          all: [{ value: '{{trigger.member}}', op: 'empty' }],
          then: [{ id: 'later', kind: 'wait', minutes: 60 }],
          otherwise: [{ id: 'hi', kind: 'post', text: 'Welcome {{trigger.member}}!' }],
        },
      ],
    },
  );
  const help = workflow(place, 'Ask for help', {
    trigger: { kind: 'command', command: 'help' },
    steps: [{ id: 'say', kind: 'post', text: '{{trigger.person}} needs help: {{trigger.text}}' }],
  });
  // The admins' check-in in every channel with the label customer.
  const checkIn: Workflow = {
    ...workflow({ labelId: mockLabelId('customer') }, 'Customer check-in', {
      trigger: { kind: 'schedule', everyMinutes: 10080 },
      steps: [
        { id: 'ask', kind: 'ask', question: 'Anything open for the customer?', actions: ['No'] },
      ],
    }),
    scope: 'workspace',
    // Paused in #general alone, where billing refused an assistant step.
    pauses: [{ channelId: general.id, reason: 'agentLimit', pausedAt: at(120) }],
  };
  // Ada's own digest, which nobody else sees, and another person's.
  const own = (ownerId: string | undefined, name: string): Workflow => ({
    ...workflow(ownerId ? { ownerId } : {}, name, {
      trigger: { kind: 'schedule', everyMinutes: 1440 },
      steps: [{ id: 'say', kind: 'post', place: general.id, text: 'Good morning' }],
    }),
    scope: 'person',
  });
  const digest = own(owner, 'Morning digest');
  const theirs = own(mockAccounts()[1]?.id, 'Their reminder');
  // Ada's recurring task the upgrade copied paused for her to check it,
  // which waits in Waiting for you.
  const report: Workflow = {
    ...own(owner, 'Plan my week'),
    enabled: false,
    pausedReason: 'review',
  };
  const there = engineeringWorkflows(place);
  return {
    workflows: [standup, welcome, help, checkIn, digest, theirs, report, ...there.workflows],
    runs: [...standupRuns(standup, newestIn(general.id)), welcomeRun(welcome), ...there.runs],
  };
}

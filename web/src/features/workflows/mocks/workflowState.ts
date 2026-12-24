// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { state as chat } from '../../chat/mocks/chatState';
import { channelHasLabel, mockLabelId } from '../../chat/mocks/labels';
import { seedWorkflows } from './seed';

type Workflow = components['schemas']['Workflow'];
type WorkflowRun = components['schemas']['WorkflowRun'];
type WorkflowVersion = components['schemas']['WorkflowVersion'];

// The workflows and their runs as the server keeps them. The mock's
// caller manages every channel's workflows, as an owner or admin would,
// unless a test says otherwise; #general holds a few until a test starts
// over with its own.

export const state: {
  workflows: Workflow[];
  runs: WorkflowRun[];
  /** The versions before each workflow's current one, by its id. */
  versions: Map<string, WorkflowVersion[]>;
  manageable: boolean;
  seeded: boolean;
} = { workflows: [], runs: [], versions: new Map(), manageable: true, seeded: false };

/** Starts the mock with the seed, or with the workflows and runs given;
 * the caller manages them. */
export function resetWorkflowsMock(workflows?: Workflow[], runs: WorkflowRun[] = []) {
  state.workflows = [...(workflows ?? [])];
  state.runs = [...runs];
  state.versions = new Map();
  state.manageable = true;
  state.seeded = workflows !== undefined;
}

/** Whether the caller manages the workflows (a member does not). */
export function setWorkflowsManageable(manageable: boolean) {
  state.manageable = manageable;
}

const versionOf = (w: Workflow): WorkflowVersion => ({
  version: w.version,
  definition: w.definition,
  createdAt: w.updatedAt,
});

/** Keeps the workflow's version once a new one takes its place. */
export function keepVersion(w: Workflow) {
  state.versions.set(w.id, [versionOf(w), ...(state.versions.get(w.id) ?? [])]);
}

/** Every version of a workflow, the newest first. */
export const versionsOf = (w: Workflow) => [versionOf(w), ...(state.versions.get(w.id) ?? [])];

/** Someone else writes a new version of the workflow named `name`: a
 * change from the version read before is a conflict. */
export function bumpWorkflowMock(name: string, definition?: Workflow['definition']) {
  const { workflows } = current();
  const i = workflows.findIndex((x) => x.name === name);
  const w = workflows[i];
  if (!w) return;
  keepVersion(w);
  workflows[i] = { ...w, version: w.version + 1, definition: definition ?? w.definition };
}

/** A workspace workflow on the label named `label`, with a command as
 * its trigger, beside the seed; for tests. */
export function mockWorkspaceWorkflow(name: string, label: string): Workflow {
  const now = '2026-12-14T09:00:00Z';
  const w: Workflow = {
    id: crypto.randomUUID(),
    scope: 'workspace',
    labelId: mockLabelId(label),
    name,
    enabled: true,
    version: 1,
    definition: {
      trigger: { kind: 'command', command: 'report' },
      steps: [{ id: 'say', kind: 'post', text: 'Weekly report' }],
    },
    autonomy: 'act',
    manageable: true,
    createdAt: now,
    updatedAt: now,
  };
  current().workflows.push(w);
  return w;
}

/** The state, seeded on first use: chat's channels exist by then. */
export function current() {
  if (!state.seeded) {
    state.seeded = true;
    const seed = seedWorkflows();
    state.workflows.push(...seed.workflows);
    state.runs.push(...seed.runs);
  }
  return state;
}

/** A workflow as the caller reads it. */
export const viewed = (w: Workflow): Workflow => ({
  ...w,
  manageable: w.proposal !== undefined || state.manageable,
});

/** The other sources' command names, which the integrations' mock binds
 * (it imports this mock, so not the other way round); none until then. */
let otherCommands: () => string[] = () => [];

export function bindMockOtherCommands(names: () => string[]) {
  otherCommands = names;
}

/** A workflow as read in a channel or alone: marked when another
 * source took its command since (an integration registered later). */
export function viewedHere(w: Workflow): Workflow {
  const command = w.definition.trigger.command;
  const taken = typeof command === 'string' && otherCommands().includes(command);
  return taken ? { ...viewed(w), commandShadowed: true } : viewed(w);
}

/** A run as the caller reads it: its data and cost only for a manager. */
export function viewedRun(r: WorkflowRun): WorkflowRun {
  if (state.manageable) return r;
  const shown = { ...r };
  delete shown.data;
  delete shown.costUsd;
  shown.steps = shown.steps.map((step) => {
    const seen = { ...step };
    delete seen.call;
    return seen;
  });
  return shown;
}

// The signed-in person: who creates, writes a version or enables a
// workflow owns it, as the server makes them.
export function ownedByCaller(): { ownerId?: string } {
  const id = mockAccounts()[0]?.id;
  return id ? { ownerId: id } : {};
}

/** A workflow changed: its channel, or each channel a workspace
 * workflow's label is on, hears of it with its ids, its person alone of
 * their own, the admin (the mock's
 * caller) without any, as the server tells every admin. */
export function changed(w: Workflow) {
  if (w.scope === 'person' || w.proposal) {
    // A person's own, or proposed to them: only its person hears of it, without a channel.
    if (w.ownerId)
      mockRealtime.emit(`user:${w.ownerId}`, { type: 'workflow.changed', workflowId: w.id });
    return;
  }
  const channels = w.channelId
    ? [w.channelId]
    : chat.channels.filter((c) => w.labelId && channelHasLabel(c.id, w.labelId)).map((c) => c.id);
  for (const channelId of channels)
    mockRealtime.emit(`channel:${channelId}`, {
      type: 'workflow.changed',
      channelId,
      workflowId: w.id,
    });
  const admin = mockAccounts()[0]?.id;
  if (admin) mockRealtime.emit(`user:${admin}`, { type: 'workflow_overview.changed' });
}

/** A run moved: on its channel, or for a person's own workflow on its
 * person's topic, without a channel. */
export function runChanged(r: WorkflowRun) {
  const ids = { workflowId: r.workflowId, runId: r.id };
  if (r.channelId) {
    mockRealtime.emit(`channel:${r.channelId}`, {
      type: 'workflow_run.changed',
      channelId: r.channelId,
      ...ids,
    });
    return;
  }
  const owner = state.workflows.find((w) => w.id === r.workflowId)?.ownerId;
  if (owner) mockRealtime.emit(`user:${owner}`, { type: 'workflow_run.changed', ...ids });
}

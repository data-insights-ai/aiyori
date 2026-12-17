// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockAccounts } from '../../identity/mocks/identity';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { mockAllowance } from './policy';

type Workflow = components['schemas']['Workflow'];
type WorkflowKind = components['schemas']['WorkflowKind'];
type WorkflowRequest = components['schemas']['WorkflowRequest'];
type WorkflowRun = components['schemas']['WorkflowRun'];

// A channel's workflows as the server keeps them, with a small catalog.
// The mock checks no definition; the server's validateWorkflow does.

const kinds: WorkflowKind[] = [
  { kind: 'member', role: 'trigger', fields: { type: 'object', properties: {} }, results: {} },
  {
    kind: 'post',
    role: 'step',
    fields: { type: 'object', required: ['kind', 'id', 'text'] },
    results: {},
  },
];

const state: { workflows: Workflow[]; runs: WorkflowRun[] } = { workflows: [], runs: [] };

// The signed-in person: who creates, writes a version or enables a
// workflow owns it, as the server makes them.
function ownedByCaller(): { ownerId?: string } {
  const id = mockAccounts()[0]?.id;
  return id ? { ownerId: id } : {};
}

/** Starts the mock with no workflow, or with those given; tests call it. */
export function resetWorkflowsMock(workflows: Workflow[] = [], runs: WorkflowRun[] = []) {
  state.workflows = [...workflows];
  state.runs = [...runs];
}

function created(body: WorkflowRequest): Workflow {
  const now = new Date().toISOString();
  return {
    id: crypto.randomUUID(),
    scope: body.scope,
    channelId: body.channelId,
    name: body.name,
    ...ownedByCaller(),
    enabled: body.enabled ?? true,
    version: 1,
    definition: body.definition,
    autonomy: 'act',
    manageable: true,
    createdAt: now,
    updatedAt: now,
  };
}

function changed(w: Workflow) {
  mockRealtime.emit(`channel:${w.channelId}`, {
    type: 'workflow.changed',
    channelId: w.channelId,
    workflowId: w.id,
  });
}

export const workflowsHandlers = [
  http.get('/workflow-kinds', ({ response }) => response(200).json({ items: kinds })),
  http.get('/workflows', ({ query, response }) =>
    response(200).json({
      items: state.workflows.filter((w) => w.channelId === query.get('channelId')),
    }),
  ),
  http.post('/workflows', async ({ request, response }) => {
    const body = await request.json();
    if (state.workflows.some((w) => w.channelId === body.channelId && w.name === body.name))
      return response('default').json(problem(409), { status: 409 });
    const w = created(body);
    state.workflows.push(w);
    changed(w);
    return response(201).json(w);
  }),
  http.post('/workflow-validations', async ({ request, response }) => {
    const body = await request.json();
    return response(200).json({
      valid: true,
      problems: [],
      places: [body.channelId],
      payers: [],
      allowed: mockAllowance(),
    });
  }),
  http.get('/workflows/{workflowId}', ({ params, response }) => {
    const w = state.workflows.find((x) => x.id === params.workflowId);
    return w ? response(200).json(w) : response('default').json(problem(404), { status: 404 });
  }),
  http.patch('/workflows/{workflowId}', async ({ params, request, response }) => {
    const i = state.workflows.findIndex((x) => x.id === params.workflowId);
    const w = state.workflows[i];
    if (!w) return response('default').json(problem(404), { status: 404 });
    const change = await request.json();
    if (change.version !== w.version)
      return response('default').json(problem(409), { status: 409 });
    const next: Workflow = {
      ...w,
      name: change.name ?? w.name,
      enabled: change.enabled ?? w.enabled,
      definition: change.definition ?? w.definition,
      autonomy: change.autonomy ?? w.autonomy,
      version: change.definition ? w.version + 1 : w.version,
      ...(change.definition || (change.enabled === true && !w.enabled) ? ownedByCaller() : {}),
      updatedAt: new Date().toISOString(),
    };
    state.workflows[i] = next;
    changed(next);
    return response(200).json(next);
  }),
  http.delete('/workflows/{workflowId}', ({ params, response }) => {
    const w = state.workflows.find((x) => x.id === params.workflowId);
    if (!w) return response('default').json(problem(404), { status: 404 });
    state.workflows = state.workflows.filter((x) => x.id !== w.id);
    changed(w);
    return response(204).empty();
  }),
  http.get('/workflows/{workflowId}/versions', ({ params, response }) => {
    const w = state.workflows.find((x) => x.id === params.workflowId);
    if (!w) return response('default').json(problem(404), { status: 404 });
    return response(200).json({
      items: [{ version: w.version, definition: w.definition, createdAt: w.updatedAt }],
    });
  }),
];

// A run started in the mock ends at once: the mock runs no step.
function runChanged(r: WorkflowRun) {
  mockRealtime.emit(`channel:${r.channelId}`, {
    type: 'workflow_run.changed',
    channelId: r.channelId,
    workflowId: r.workflowId,
    runId: r.id,
  });
}

function startedRun(w: Workflow, text?: string): WorkflowRun {
  const now = new Date().toISOString();
  const caller = mockAccounts()[0]?.id;
  return {
    id: crypto.randomUUID(),
    workflowId: w.id,
    version: w.version,
    channelId: w.channelId,
    state: 'succeeded',
    trigger: 'command',
    ...(caller ? { startedBy: caller } : {}),
    steps: [],
    ...(text ? { data: { 'trigger.text': text } } : {}),
    createdAt: now,
    updatedAt: now,
    endedAt: now,
  };
}

function findRun(id: string) {
  return state.runs.find((r) => r.id === id);
}

export const workflowRunsHandlers = [
  http.get('/workflows/{workflowId}/runs', ({ params, response }) =>
    response(200).json({
      items: state.runs.filter((r) => r.workflowId === params.workflowId).reverse(),
    }),
  ),
  http.post('/workflows/{workflowId}/runs', async ({ params, request, response }) => {
    const w = state.workflows.find((x) => x.id === params.workflowId);
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!w.enabled || w.definition.trigger.kind !== 'command')
      return response('default').json(problem(409), { status: 409 });
    const body = await request.json();
    const r = startedRun(w, body.text);
    state.runs.push(r);
    runChanged(r);
    return response(201).json(r);
  }),
  http.get('/workflow-runs/{workflowRunId}', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    return r ? response(200).json(r) : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/workflow-runs/{workflowRunId}/cancel', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    if (!r) return response('default').json(problem(404), { status: 404 });
    if (r.endedAt) return response('default').json(problem(409), { status: 409 });
    const now = new Date().toISOString();
    Object.assign(r, { state: 'canceled', updatedAt: now, endedAt: now });
    runChanged(r);
    return response(200).json(r);
  }),
  http.post('/workflow-runs/{workflowRunId}/retry', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    if (!r) return response('default').json(problem(404), { status: 404 });
    if (r.state !== 'failed') return response('default').json(problem(409), { status: 409 });
    Object.assign(r, { state: 'running', updatedAt: new Date().toISOString() });
    delete r.endedAt;
    delete r.error;
    runChanged(r);
    return response(200).json(r);
  }),
];

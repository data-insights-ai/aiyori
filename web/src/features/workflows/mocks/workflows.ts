// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { nameTaken, problem, versionStale } from '../../../mocks/problem';
import { mockAllowance } from './policy';
import { mockKinds, mockProblems } from './validation';
import { changed, current, ownedByCaller, state, viewed } from './workflowState';

type Workflow = components['schemas']['Workflow'];
type WorkflowRequest = components['schemas']['WorkflowRequest'];

// A channel's workflows as the server keeps them, with its catalog. The
// mock checks what the editor marks on its fields (mockProblems) and
// refuses to store a definition with a problem, as the server does.

const invalid = () => problem(422, 'the definition has problems');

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

const forbidden = () => problem(403);

/** The workflow with a change applied, as updateWorkflow stores it. */
function applied(w: Workflow, change: components['schemas']['WorkflowChange']): Workflow {
  const { pausedReason, ...rest } = w;
  return {
    ...rest,
    // A person's choice ends the engine's pause and its reason.
    ...(change.enabled === undefined && pausedReason ? { pausedReason } : {}),
    name: change.name ?? w.name,
    enabled: change.enabled ?? w.enabled,
    definition: change.definition ?? w.definition,
    autonomy: change.autonomy ?? w.autonomy,
    version: change.definition ? w.version + 1 : w.version,
    ...(change.definition || (change.enabled === true && !w.enabled) ? ownedByCaller() : {}),
    updatedAt: new Date().toISOString(),
  };
}

/** Whether the caller reads a channel, as chat lets them: an admin too
 * only a private channel they are in. */
const readable = (channelId: string) =>
  chat.channels.some((c) => c.id === channelId && c.kind === 'public' && !c.encrypted) ||
  (chat.members.get(channelId)?.has(me()) ?? false);

/** The workflows of the channels the caller reads by id after a cursor,
 * as admins page them. */
function page(cursor: string | null, limit: number) {
  const sorted = current()
    .workflows.filter((w) => readable(w.channelId))
    .sort((a, b) => a.id.localeCompare(b.id));
  const after = cursor ? sorted.filter((w) => w.id > cursor) : sorted;
  const items = after.slice(0, limit);
  const next = items.length === limit && after.length > limit ? items.at(-1)?.id : undefined;
  return { items: items.map(viewed), ...(next ? { nextCursor: next } : {}) };
}

export const workflowsHandlers = [
  http.get('/workflow-kinds', ({ response }) => response(200).json({ items: mockKinds })),
  http.get('/workflows', ({ query, response }) => {
    const channelId = query.get('channelId');
    if (!channelId) {
      if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
      return response(200).json(page(query.get('cursor'), Number(query.get('limit') ?? 50)));
    }
    return response(200).json({
      items: current()
        .workflows.filter((w) => w.channelId === channelId)
        .map(viewed),
    });
  }),
  http.post('/workflows', async ({ request, response }) => {
    const body = await request.json();
    const { workflows } = current();
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    if (mockProblems(body).length > 0) return response('default').json(invalid(), { status: 422 });
    if (workflows.some((w) => w.channelId === body.channelId && w.name === body.name))
      return response('default').json(nameTaken(), { status: 409 });
    const w = created(body);
    workflows.push(w);
    changed(w);
    return response(201).json(w);
  }),
  http.post('/workflow-validations', async ({ request, response }) => {
    const body = await request.json();
    const problems = mockProblems(body);
    return response(200).json({
      valid: problems.length === 0,
      problems,
      places: [body.channelId],
      payers: [],
      allowed: mockAllowance(),
    });
  }),
  http.get('/workflows/{workflowId}', ({ params, response }) => {
    const w = current().workflows.find((x) => x.id === params.workflowId);
    return w
      ? response(200).json(viewed(w))
      : response('default').json(problem(404), { status: 404 });
  }),
  http.patch('/workflows/{workflowId}', async ({ params, request, response }) => {
    const { workflows } = current();
    const i = workflows.findIndex((x) => x.id === params.workflowId);
    const w = workflows[i];
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    const change = await request.json();
    if (change.version !== w.version)
      return response('default').json(versionStale(), { status: 409 });
    if (change.definition && mockProblems({ ...w, definition: change.definition }).length > 0)
      return response('default').json(invalid(), { status: 422 });
    const taken = (o: Workflow) => o.id !== w.id && o.channelId === w.channelId;
    if (change.name !== undefined && workflows.some((o) => taken(o) && o.name === change.name))
      return response('default').json(nameTaken(), { status: 409 });
    const next = applied(w, change);
    workflows[i] = next;
    changed(next);
    return response(200).json(next);
  }),
  http.delete('/workflows/{workflowId}', ({ params, response }) => {
    const s = current();
    const w = s.workflows.find((x) => x.id === params.workflowId);
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    s.workflows = s.workflows.filter((x) => x.id !== w.id);
    s.runs = s.runs.filter((r) => r.workflowId !== w.id);
    changed(w);
    return response(204).empty();
  }),
  http.get('/workflows/{workflowId}/versions', ({ params, response }) => {
    const w = current().workflows.find((x) => x.id === params.workflowId);
    if (!w) return response('default').json(problem(404), { status: 404 });
    return response(200).json({
      items: [{ version: w.version, definition: w.definition, createdAt: w.updatedAt }],
    });
  }),
];

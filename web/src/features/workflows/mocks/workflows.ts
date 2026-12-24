// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, state as chat } from '../../chat/mocks/chatState';
import { mockIsGuest } from '../../identity/mocks/identity';
import { channelHasLabel } from '../../chat/mocks/labels';
import { http } from '../../../mocks/http';
import { nameTaken, problem, versionStale } from '../../../mocks/problem';
import { asDraftMock, changedDraftMock, maxDraftsMock, visibleMock } from './drafts';
import { mockAllowance, mockPersonPolicy } from './policy';
import { mockKinds, mockProblems } from './validation';
import {
  changed,
  current,
  keepVersion,
  ownedByCaller,
  state,
  versionsOf,
  viewed,
  viewedHere,
} from './workflowState';
import { reviewChangedMock } from './asks';

type Workflow = components['schemas']['Workflow'];
type WorkflowRequest = components['schemas']['WorkflowRequest'];

// A channel's workflows as the server keeps them, with its catalog. The
// mock checks what the editor marks on its fields (mockProblems) and
// refuses to store a definition with a problem, as the server does.

const invalid = () => problem(422, 'the definition has problems');

function created(body: WorkflowRequest): Workflow {
  const now = new Date().toISOString();
  const workspace = body.scope === 'workspace';
  return {
    id: crypto.randomUUID(),
    scope: body.scope,
    // A workspace workflow's place is its label; it has no owner. A
    // person's own has no channel.
    ...(workspace ? { labelId: body.labelId ?? '' } : {}),
    ...(body.scope === 'channel' ? { channelId: body.channelId ?? '' } : {}),
    name: body.name,
    ...(workspace ? {} : ownedByCaller()),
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
  const next = {
    ...rest,
    // A person's choice ends the engine's pause and its reason.
    ...(change.enabled === undefined && pausedReason ? { pausedReason } : {}),
    name: change.name ?? w.name,
    enabled: change.enabled ?? w.enabled,
    definition: change.definition ?? w.definition,
    autonomy: change.autonomy ?? w.autonomy,
    version: change.definition ? w.version + 1 : w.version,
    ...(w.scope === 'channel' && (change.definition || (change.enabled === true && !w.enabled))
      ? ownedByCaller()
      : {}),
    updatedAt: new Date().toISOString(),
  };
  return w.proposal ? changedDraftMock(w, next) : next;
}

/** Whether a workflow is the caller's own (scope person). */
const isOwn = (w: Workflow) => w.scope === 'person' && w.ownerId === ownedByCaller().ownerId;

/** Whether the caller changes a workflow: their own, or as a manager. */
const mayChange = (w: Workflow) =>
  isOwn(w) || (w.proposal ? visibleMock(w) : w.scope !== 'person' && state.manageable);

/** Whether the caller reads a channel, as chat lets them: an admin too
 * only a private channel they are in. */
const readable = (channelId: string) =>
  chat.channels.some((c) => c.id === channelId && c.kind === 'public' && !c.encrypted) ||
  (chat.members.get(channelId)?.has(me()) ?? false);

/** The workspace workflows a channel's labels bring, as they stand
 * there; none in a direct, encrypted or archived channel. */
function brought(channelId: string): Workflow[] {
  const c = chat.channels.find((x) => x.id === channelId);
  if (!c || c.kind === 'direct' || c.encrypted || c.archived) return [];
  return current()
    .workflows.filter((w) => w.labelId && channelHasLabel(channelId, w.labelId))
    .map((w) => inChannel(w, channelId));
}

/** A workspace workflow as it stands in one channel: disabled with its
 * pause's reason where it paused there; a channel's list says nothing of
 * the other channels. */
function inChannel(w: Workflow, channelId: string): Workflow {
  const there = { ...viewed(w), channelId };
  delete there.pausedChannels;
  delete there.pauses;
  const pause = w.pauses?.find((p) => p.channelId === channelId);
  return pause ? { ...there, enabled: false, pausedReason: pause.reason, pauses: [pause] } : there;
}

/** In how many channels with a workspace workflow's label, of those the
 * admin reads, an enabled workflow of the channel's own has its command,
 * which runs there instead. */
function takenIn(w: Workflow): number {
  const command = w.definition.trigger.command;
  const labelId = w.labelId;
  if (w.scope !== 'workspace' || typeof command !== 'string' || !labelId) return 0;
  const channels = current()
    .workflows.filter(
      (o) =>
        o.scope !== 'workspace' &&
        o.enabled &&
        o.definition.trigger.kind === 'command' &&
        o.definition.trigger.command === command &&
        channelHasLabel(o.channelId ?? '', labelId) &&
        readable(o.channelId ?? ''),
    )
    .map((o) => o.channelId);
  return new Set(channels).size;
}

/** The workspace workflows (scope workspace, each with the channels it
 * paused in) or those of the channels the caller reads (scope channel),
 * or both, by id after a cursor, as admins page them. */
function page(cursor: string | null, limit: number, scope: string | null) {
  const sorted = current()
    .workflows.filter((w) =>
      w.scope === 'person' || w.proposal
        ? false
        : w.scope === 'workspace'
          ? scope !== 'channel'
          : scope !== 'workspace' && readable(w.channelId ?? ''),
    )
    .sort((a, b) => a.id.localeCompare(b.id));
  const after = cursor ? sorted.filter((w) => w.id > cursor) : sorted;
  const items = after.slice(0, limit);
  const next = items.length === limit && after.length > limit ? items.at(-1)?.id : undefined;
  // A workspace workflow counts the channels it paused in alone, and
  // lists those the admin reads; and the channels with its label whose
  // own workflow has its command.
  const overviewed = (w: Workflow) => {
    const taken = takenIn(w);
    const base = taken > 0 ? { ...viewed(w), commandTakenIn: taken } : viewed(w);
    if (!w.pauses?.length) return base;
    const { pauses, ...rest } = base;
    const shown = (pauses ?? []).filter((p) => readable(p.channelId));
    return {
      ...rest,
      pausedChannels: w.pauses.length,
      ...(shown.length > 0 ? { pauses: shown } : {}),
    };
  };
  return { items: items.map(overviewed), ...(next ? { nextCursor: next } : {}) };
}

export const workflowsHandlers = [
  http.get('/workflow-kinds', ({ response }) => response(200).json({ items: mockKinds })),
  http.get('/workflows', ({ query, response }) => {
    const channelId = query.get('channelId');
    if (!channelId) {
      // A person's own workflows, which nobody else sees; a guest has none.
      if (query.get('scope') === 'person' && mockIsGuest())
        return response('default').json(forbidden(), { status: 403 });
      if (query.get('scope') === 'person')
        return response(200).json({
          items: current()
            .workflows.filter(isOwn)
            .map((w) => ({ ...viewedHere(w), manageable: true })),
        });
      if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
      return response(200).json(
        page(query.get('cursor'), Number(query.get('limit') ?? 50), query.get('scope')),
      );
    }
    return response(200).json({
      items: [
        ...current()
          .workflows.filter((w) => w.channelId === channelId && visibleMock(w))
          .map(viewedHere),
        ...brought(channelId),
      ],
    });
  }),
  http.post('/workflows', async ({ request, response }) => {
    const body = await request.json();
    const { workflows } = current();
    const own = body.scope === 'person';
    const draft = body.draft === true;
    // A guest owns no workflow.
    if (own && mockIsGuest()) return response('default').json(forbidden(), { status: 403 });
    if (!own && !state.manageable) return response('default').json(forbidden(), { status: 403 });
    if (own && !mockPersonPolicy().on)
      return response('default').json(forbidden(), { status: 403 });
    if (mockProblems(body).length > 0) return response('default').json(invalid(), { status: 422 });
    const same = (w: Workflow) =>
      !w.proposal && (own ? isOwn(w) : w.scope === body.scope && w.channelId === body.channelId);
    if (draft) {
      if (body.scope === 'workspace') return response('default').json(invalid(), { status: 422 });
      if (workflows.filter((w) => w.proposal && visibleMock(w)).length >= maxDraftsMock)
        return response('default').json(problem(409), { status: 409 });
      const proposed = asDraftMock(created(body), me());
      workflows.push(proposed);
      changed(proposed);
      reviewChangedMock(proposed);
      return response(201).json(proposed);
    }
    if (workflows.some((w) => same(w) && w.name === body.name))
      return response('default').json(nameTaken(), { status: 409 });
    if (
      own &&
      workflows.filter((w) => isOwn(w) && !w.proposal).length >= mockPersonPolicy().perPerson
    )
      return response('default').json(problem(409), { status: 409 });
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
      places: body.channelId ? [body.channelId] : [],
      payers: [],
      allowed: mockAllowance(),
    });
  }),
  http.get('/workflows/{workflowId}', ({ params, response }) => {
    const w = current().workflows.find((x) => x.id === params.workflowId && visibleMock(x));
    return w
      ? response(200).json(viewedHere(w))
      : response('default').json(problem(404), { status: 404 });
  }),
  http.patch('/workflows/{workflowId}', async ({ params, request, response }) => {
    const { workflows } = current();
    const i = workflows.findIndex((x) => x.id === params.workflowId && visibleMock(x));
    const w = workflows[i];
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!mayChange(w)) return response('default').json(forbidden(), { status: 403 });
    const change = await request.json();
    // Its own operation sets what a built-in workflow is.
    if (w.builtIn && (change.name ?? change.definition ?? change.autonomy) !== undefined)
      return response('default').json(invalid(), { status: 422 });
    if (change.version !== w.version)
      return response('default').json(versionStale(), { status: 409 });
    if (change.definition && mockProblems({ ...w, definition: change.definition }).length > 0)
      return response('default').json(invalid(), { status: 422 });
    const taken = (o: Workflow) =>
      o.id !== w.id && !o.proposal && o.scope === w.scope && o.channelId === w.channelId;
    if (change.name !== undefined && workflows.some((o) => taken(o) && o.name === change.name))
      return response('default').json(nameTaken(), { status: 409 });
    const next = applied(w, change);
    if (next.version > w.version && !w.proposal) keepVersion(w);
    workflows[i] = next;
    changed(next);
    reviewChangedMock(w);
    return response(200).json(next);
  }),
  http.delete('/workflows/{workflowId}', ({ params, response }) => {
    const s = current();
    const w = s.workflows.find((x) => x.id === params.workflowId && visibleMock(x));
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!mayChange(w)) return response('default').json(forbidden(), { status: 403 });
    s.workflows = s.workflows.filter((x) => x.id !== w.id);
    s.runs = s.runs.filter((r) => r.workflowId !== w.id);
    changed(w);
    reviewChangedMock(w);
    return response(204).empty();
  }),
  http.post('/workflows/{workflowId}/resume', async ({ params, request, response }) => {
    const w = current().workflows.find((x) => x.id === params.workflowId && visibleMock(x));
    if (!w) return response('default').json(problem(404), { status: 404 });
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    if (w.scope !== 'workspace')
      return response('default').json(problem(409, 'a channel’s workflow pauses as a whole'), {
        status: 409,
      });
    const { channelId } = await request.json();
    const pauses = (w.pauses ?? []).filter((p) => p.channelId !== channelId);
    if (pauses.length !== (w.pauses ?? []).length) {
      if (pauses.length > 0) w.pauses = pauses;
      else delete w.pauses;
      changed(w);
    }
    return response(200).json(inChannel(w, channelId));
  }),
  http.get('/workflows/{workflowId}/versions', ({ params, query, response }) => {
    const w = current().workflows.find((x) => x.id === params.workflowId && visibleMock(x));
    if (!w) return response('default').json(problem(404), { status: 404 });
    const before = Number(query.get('cursor') ?? Infinity);
    const older = versionsOf(w).filter((v) => v.version < before);
    const items = older.slice(0, Number(query.get('limit') ?? 50));
    const last = items.at(-1);
    return response(200).json({
      items,
      ...(last && items.length < older.length ? { nextCursor: String(last.version) } : {}),
    });
  }),
];

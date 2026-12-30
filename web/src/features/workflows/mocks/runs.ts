// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { channelHasLabel } from '../../chat/mocks/labels';
import { addMessage } from '../../chat/mocks/chatState';
import { emitPosted } from '../../chat/mocks/fromBob';
import { seededAccount } from '../../integrations/mocks/integrationAccounts';
import { mockAccounts } from '../../identity/mocks/identity';
import { http } from '../../../mocks/http';
import { pageInOrder } from '../../../mocks/keyset';
import { problem } from '../../../mocks/problem';
import { mockPersonPolicy } from './policy';
import { current, runChanged, state, viewedRun } from './workflowState';

type Workflow = components['schemas']['Workflow'];
type WorkflowRun = components['schemas']['WorkflowRun'];

// A workflow's runs. A run started in the mock ends at once: the mock
// runs no step.

function startedRun(w: Workflow, channelId: string | undefined, text?: string): WorkflowRun {
  const now = new Date().toISOString();
  const caller = mockAccounts()[0]?.id;
  return {
    id: crypto.randomUUID(),
    workflowId: w.id,
    version: w.version,
    ...(channelId ? { channelId } : {}),
    state: 'succeeded',
    trigger: 'command',
    ...(caller ? { startedBy: caller } : {}),
    steps: [],
    ...(text ? { data: { 'trigger.text': text } } : {}),
    costUsd: 0,
    createdAt: now,
    updatedAt: now,
    endedAt: now,
  };
}

function findRun(id: string) {
  return current().runs.find((r) => r.id === id);
}

const forbidden = () => problem(403);

export const workflowRunsHandlers = [
  // A workspace workflow's runs in one channel, or in every one.
  http.get('/workflows/{workflowId}/runs', ({ params, query, response }) => {
    const channelId = query.get('channelId');
    const runs = current()
      .runs.filter(
        (r) => r.workflowId === params.workflowId && (!channelId || r.channelId === channelId),
      )
      .reverse()
      .map(viewedRun);
    return response(200).json(pageInOrder(runs, (run) => run.id, query));
  }),
  http.post('/workflows/{workflowId}/runs', async ({ params, request, response }) => {
    const { workflows, runs } = current();
    const w = workflows.find((x) => x.id === params.workflowId);
    if (!w || w.proposal) return response('default').json(problem(404), { status: 404 });
    if (!w.enabled || w.definition.trigger.kind !== 'command')
      return response('default').json(problem(409), { status: 409 });
    const body = await request.json();
    // A person's own runs in no channel, and not while the policy turns
    // people's own workflows off.
    if (w.scope === 'person' && !mockPersonPolicy().on)
      return response('default').json(problem(403), { status: 403 });
    const channelId = w.scope === 'workspace' ? body.channelId : w.channelId;
    if (!channelId && w.scope !== 'person')
      return response('default').json(problem(409), { status: 409 });
    const r = startedRun(w, channelId, body.text);
    runs.push(r);
    runChanged(r);
    return response(201).json(viewedRun(r));
  }),
  http.get('/workflow-runs/{workflowRunId}', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    return r
      ? response(200).json(viewedRun(r))
      : response('default').json(problem(404), { status: 404 });
  }),
  http.post('/workflow-runs/{workflowRunId}/cancel', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    if (!r) return response('default').json(problem(404), { status: 404 });
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    if (r.endedAt) return response('default').json(problem(409), { status: 409 });
    const now = new Date().toISOString();
    Object.assign(r, { state: 'canceled', updatedAt: now, endedAt: now });
    delete r.waitUntil;
    runChanged(r);
    return response(200).json(r);
  }),
  http.post('/workflow-runs/{workflowRunId}/retry', ({ params, response }) => {
    const r = findRun(params.workflowRunId);
    if (!r) return response('default').json(problem(404), { status: 404 });
    if (!state.manageable) return response('default').json(forbidden(), { status: 403 });
    if (r.state !== 'failed') return response('default').json(problem(409), { status: 409 });
    Object.assign(r, { state: 'running', updatedAt: new Date().toISOString() });
    delete r.endedAt;
    delete r.error;
    runChanged(r);
    return response(200).json(r);
  }),
];

/** The enabled workflows of a channel with a command, its own then the
 * workspace workflows its labels bring, each command once: the
 * composer's menu, as the server lists them (source workflow). */
function commandWorkflowsIn(channelId: string): Workflow[] {
  const all = current().workflows.filter(
    (w) =>
      w.enabled &&
      typeof w.definition.trigger.command === 'string' &&
      (w.channelId === channelId ||
        (w.labelId !== undefined &&
          channelHasLabel(channelId, w.labelId) &&
          !w.pauses?.some((p) => p.channelId === channelId))),
  );
  return [...all.filter((w) => w.scope === 'channel'), ...all.filter((w) => w.scope !== 'channel')];
}

/** The workflows' commands in a channel, for the integrations' mock menu. */
export function mockWorkflowCommandsIn(channelId: string) {
  return commandWorkflowsIn(channelId).map((w) => ({
    name: String(w.definition.trigger.command),
    description: w.name,
    argumentHint: JSON.stringify(w.definition).includes('trigger.text') ? '[text]' : '',
    source: 'workflow' as const,
  }));
}

/** Typing a workflow's command starts its run, as runCommand does; its
 * first step that asks an agent posts the question, with what was typed. */
export function mockRunWorkflowCommand(
  channelId: string,
  name: string,
  text: string,
  threadRootId?: string,
) {
  const w = commandWorkflowsIn(channelId).find((x) => x.definition.trigger.command === name);
  if (!w) return undefined;
  const r = startedRun(w, channelId, text);
  current().runs.push(r);
  runChanged(r);
  const ask = w.definition.steps.find((s) => s.kind === 'agent');
  if (ask && r.startedBy)
    emitPosted(
      addMessage(
        channelId,
        seededAccount('Deploy bot').id,
        `<@${String(ask.agentId)}> ${String(ask.instruction)}`,
        {
          ...(threadRootId ? { threadRootId } : {}),
          command: { userId: r.startedBy, text: `/${name} ${text}`.trim(), workflowName: w.name },
        },
      ),
    );
  return { visibility: 'public' as const, workflowRunId: r.id };
}

/** The workflows with the most runs started in the last hour, each in its
 * channel, with their runs running or waiting, as the server counts them. */
export const workflowRunUseHandlers = [
  http.get('/workflow-run-use', ({ response }) => {
    const since = Date.now() - 3_600_000;
    const use = new Map<string, components['schemas']['WorkflowRunUseItem']>();
    for (const r of current().runs) {
      const recent = Date.parse(r.createdAt) > since && r.state !== 'skipped';
      const open = r.state === 'running' || r.state === 'waiting';
      // A person's own workflow's runs have no channel, and no admin sees them.
      if ((!recent && !open) || r.channelId === undefined) continue;
      const key = `${r.workflowId} ${r.channelId}`;
      const u = use.get(key) ?? {
        workflowId: r.workflowId,
        name: current().workflows.find((w) => w.id === r.workflowId)?.name ?? '',
        channelId: r.channelId,
        runsLastHour: 0,
        runsOpen: 0,
      };
      use.set(key, {
        ...u,
        runsLastHour: u.runsLastHour + (recent ? 1 : 0),
        runsOpen: u.runsOpen + (open ? 1 : 0),
      });
    }
    const items = [...use.values()].sort(
      (a, b) => b.runsLastHour - a.runsLastHour || b.runsOpen - a.runsOpen,
    );
    return response(200).json({ workflows: items.slice(0, 10) });
  }),
];

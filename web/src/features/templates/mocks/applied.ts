// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { me } from '../../chat/mocks/chatState';
import { shipped } from './templates';

type Application = components['schemas']['AssistantTemplateApplication'];
type Applied = components['schemas']['AppliedAssistantTemplate'];
type Part = components['schemas']['AssistantTemplatePart'];
type PreviewPart = components['schemas']['AssistantTemplatePreviewPart'];
type Problem = components['schemas']['AssistantTemplateProblem'];
type Outcome = components['schemas']['AppliedAssistantTemplateRemovedPart']['outcome'];

// Previewing, applying and removing the shipped templates. The mock puts the values
// into the parts and creates nothing elsewhere: the assistant and the
// workflow get ids of their own. The signed-in person may create every
// part but a workflow in a channel whose id ends in "0000ff", which the
// mock refuses to show a refusal.

const refusedChannel = /0000ff$/;
const order = ['assistant', 'membership', 'workflow', 'skill'];

const state = { applied: [] as Applied[] };

/** Starts over after each test. */
export function resetAppliedMock() {
  state.applied = [];
}

// A value inside a longer text renders only as a string, number or boolean.
function text(v: unknown): string {
  return typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean' ? String(v) : '';
}

function render(value: unknown, values: Record<string, unknown>): unknown {
  if (typeof value === 'string') {
    const whole = /^\{\{params\.(\w+)\}\}$/.exec(value)?.[1];
    if (whole !== undefined) return values[whole];
    return value.replace(/\{\{params\.(\w+)\}\}/g, (_, name: string) => text(values[name]));
  }
  if (Array.isArray(value)) return value.map((v) => render(v, values));
  if (value && typeof value === 'object')
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, render(v, values)]));
  return value;
}

function problems(body: Application): Problem[] {
  const d = shipped.find((t) => t.id === body.templateId);
  const missing: Problem[] = (d?.parameters ?? [])
    .filter((p) => body.values[p.name] === undefined || body.values[p.name] === '')
    .map((p) => ({ path: `/values/${p.name}`, code: 'needed', message: 'is needed' }));
  const a = body.assistant;
  if (a.assistantId !== undefined || (a.owner && a.provider && a.model)) return missing;
  return [
    {
      path: '/assistant',
      code: 'oneOf',
      params: { values: 'assistantId, or owner, provider and model' },
      message: 'one of assistantId, or owner, provider and model',
    },
    ...missing,
  ];
}

function assistantPreview(p: Part, body: Application): NonNullable<PreviewPart['assistant']> {
  const existing = body.assistant.assistantId;
  return {
    ...(existing !== undefined ? { assistantId: existing } : {}),
    displayName: p.displayName ?? '',
    instructions: existing !== undefined ? 'Its own instructions.' : (p.instructions ?? ''),
    keepsInstructions: existing !== undefined,
    provider: body.assistant.provider ?? 'anthropic',
    model: body.assistant.model ?? 'claude-sonnet-5-5',
    keyed: true,
  };
}

function addWorkflow(out: PreviewPart, p: Part): void {
  if (!p.definition) return;
  const channel = p.channelId;
  out.workflow = {
    name: p.name ?? '',
    definition: p.definition,
    payers: p.definition.steps
      .filter((s) => s.kind === 'assistant')
      .map((s) => ({
        stepId: String(s.id),
        side: 'channel',
        ...(channel ? { channelId: channel } : {}),
      })),
  };
  if (refusedChannel.test(channel ?? ''))
    out.refusal = {
      code: 'forbidden',
      message: 'you may not create this part, or the API key lacks the scope of its operation',
    };
}

function previewPart(p: Part, i: number, body: Application): PreviewPart {
  const out: PreviewPart = { part: i, kind: p.kind };
  if (p.kind === 'assistant') out.assistant = assistantPreview(p, body);
  if (p.channelId !== undefined) out.channelId = p.channelId;
  if (p.kind === 'membership') out.alreadyMember = false;
  if (p.kind === 'workflow') addWorkflow(out, p);
  if (p.kind === 'skill')
    out.skill = { files: p.files ?? [], digest: 'sha256:mock', approves: true };
  return out;
}

function preview(d: (typeof shipped)[number], body: Application) {
  const found = problems(body);
  const parts =
    found.length > 0
      ? []
      : d.parts
          .map((part, i) => ({ part: render(part, body.values) as Part, i }))
          .sort((a, b) => order.indexOf(a.part.kind) - order.indexOf(b.part.kind))
          .map(({ part, i }) => previewPart(part, i, body));
  return {
    templateId: d.id,
    templateVersion: d.version,
    applicable: found.length === 0 && parts.every((p) => !p.refusal),
    problems: found,
    parts,
  };
}

function appliedPart(p: PreviewPart, body: Application): Applied['parts'][number] {
  const existing = p.kind === 'assistant' ? body.assistant.assistantId : undefined;
  const id = existing ?? (p.kind === 'membership' ? p.channelId : undefined) ?? crypto.randomUUID();
  return {
    part: p.part,
    kind: p.kind,
    id,
    created: existing === undefined,
    ...(p.kind === 'skill' ? { approved: true } : {}),
  };
}

// removed is what removing does to a part: what applying created goes,
// a created assistant is disabled unless kept, the rest stays.
function removed(p: Applied['parts'][number], keepAssistant: boolean): Outcome {
  if (!p.created) return 'kept';
  if (p.kind !== 'assistant') return 'removed';
  return keepAssistant ? 'kept' : 'disabled';
}

export const appliedHandlers = [
  http.post('/assistant-template-previews', async ({ request, response }) => {
    const body = await request.json();
    const d = shipped.find((t) => t.id === body.templateId);
    if (!d) return response('default').json(problem(404), { status: 404 });
    return response(200).json(preview(d, body));
  }),
  http.post('/applied-assistant-templates', async ({ request, response }) => {
    const body = await request.json();
    const d = shipped.find((t) => t.id === body.templateId);
    if (!d) return response('default').json(problem(404), { status: 404 });
    if (body.templateVersion !== d.version)
      return response('default').json(problem(409), { status: 409 });
    const p = preview(d, body);
    if (p.problems.length > 0) return response('default').json(problem(422), { status: 422 });
    if (!p.applicable) return response('default').json(problem(403), { status: 403 });
    const applied: Applied = {
      id: crypto.randomUUID(),
      templateId: d.id,
      source: 'shipped',
      templateVersion: d.version,
      values: body.values,
      appliedBy: me(),
      ...(body.assistant.owner === 'organization' ? {} : { ownerId: me() }),
      appliedAt: new Date().toISOString(),
      parts: p.parts.map((part) => appliedPart(part, body)),
    };
    state.applied.unshift(applied);
    mockRealtime.emit(`user:${me()}`, {
      type: 'applied-assistant-template.changed',
      appliedId: applied.id,
    });
    return response(201).json(applied);
  }),
  http.get('/applied-assistant-templates', ({ response }) =>
    response(200).json({ items: state.applied }),
  ),
  http.get('/applied-assistant-templates/{appliedId}', ({ params, response }) => {
    const a = state.applied.find((x) => x.id === params.appliedId);
    return a ? response(200).json(a) : response('default').json(problem(404), { status: 404 });
  }),
  http.delete('/applied-assistant-templates/{appliedId}', ({ params, request, response }) => {
    const a = state.applied.find((x) => x.id === params.appliedId);
    if (!a) return response('default').json(problem(404), { status: 404 });
    const keep = new URL(request.url).searchParams.get('keepAssistant') === 'true';
    state.applied = state.applied.filter((x) => x !== a);
    mockRealtime.emit(`user:${me()}`, {
      type: 'applied-assistant-template.changed',
      appliedId: a.id,
    });
    return response(200).json({
      appliedId: a.id,
      parts: a.parts.map((p) => ({
        part: p.part,
        kind: p.kind,
        id: p.id,
        outcome: removed(p, keep),
      })),
    });
  }),
];

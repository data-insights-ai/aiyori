// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { addChannel, me, state as chat } from '../../chat/mocks/chatState';
import type { shipped } from './templates';
import { templateMock } from './written';

type Application = components['schemas']['AgentTemplateApplication'];
type Applied = components['schemas']['AppliedAgentTemplate'];
type Part = components['schemas']['AgentTemplatePart'];
type PreviewPart = components['schemas']['AgentTemplatePreviewPart'];
type Problem = components['schemas']['AgentTemplateProblem'];
type Content = components['schemas']['AppliedAgentTemplatePartContent'];
type Outcome = components['schemas']['AppliedAgentTemplateRemovedPart']['outcome'];

// Previewing, applying and removing the templates. The mock puts the values
// into the parts and creates only a channel part's channel: the assistant
// the workflow, the data set and the document get ids of their own. The signed-in person is an admin
// in a browser session, who may invite the guests. The signed-in person may create every
// part but a workflow in a channel whose id ends in "0000ff", which the
// mock refuses to show a refusal.

const refusedChannel = /0000ff$/;
const order = ['channel', 'agent', 'membership', 'dataset', 'workflow', 'skill', 'document'];
const zero = '00000000-0000-0000-0000-000000000000';

/** What applying keeps: written is what each part said then (updates.ts). */
export const state = { applied: [] as Applied[], written: new Map<string, Content>() };

/** An applied part: a membership has its channel's id. */
export const keyOf = (p: { kind: string; id: string }) => `${p.kind}:${p.id}`;

/** Starts over after each test. */
export function resetAppliedMock() {
  state.applied = [];
  state.written.clear();
}

/** What a part says, in the fields its kind has. */
export function contentOf(p: PreviewPart): Content {
  if (p.channel) return { name: p.channel.name, topic: p.channel.topic };
  if (p.agent) return { name: p.agent.displayName, instructions: p.agent.instructions };
  if (p.dataSet) return { name: p.dataSet.name, columns: p.dataSet.columns };
  if (p.workflow) return { name: p.workflow.name, definition: p.workflow.definition };
  if (p.skill) return { files: p.skill.files };
  if (!p.document) return {};
  const { title, markdown } = p.document;
  return { ...(title === undefined ? {} : { title }), markdown };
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
  const d = templateMock(body.templateId)?.definition;
  const missing: Problem[] = (d?.parameters ?? [])
    .filter((p) => body.values[p.name] === undefined || body.values[p.name] === '')
    .map((p) => ({ path: `/values/${p.name}`, code: 'needed', message: 'is needed' }));
  const a = body.agent;
  if (a.agentId !== undefined || (a.owner && a.provider && a.model)) return missing;
  return [
    {
      path: '/agent',
      code: 'oneOf',
      params: { values: 'agentId, or owner, provider and model' },
      message: 'one of agentId, or owner, provider and model',
    },
    ...missing,
  ];
}

function assistantPreview(p: Part, body: Application): NonNullable<PreviewPart['agent']> {
  const existing = body.agent.agentId;
  return {
    ...(existing !== undefined ? { agentId: existing } : {}),
    displayName: p.displayName ?? '',
    instructions: existing !== undefined ? 'Its own instructions.' : (p.instructions ?? ''),
    keepsInstructions: existing !== undefined,
    provider: body.agent.provider ?? 'anthropic',
    model: body.agent.model ?? 'claude-sonnet-5-5',
    keyed: true,
  };
}

function addWorkflow(out: PreviewPart, p: Part): void {
  if (!p.definition) return;
  const channel = p.scope === 'person' ? undefined : p.channelId;
  out.workflow = {
    name: p.name ?? '',
    scope: p.scope ?? 'channel',
    enabled: p.definition.steps.every((s) => s.kind !== 'dataset'),
    definition: p.definition,
    payers: p.definition.steps
      .filter((s) => s.kind === 'agent')
      .map((s) => ({
        stepId: String(s.id),
        side: p.scope === 'person' ? ('personal' as const) : ('channel' as const),
        ...(channel ? { channelId: channel } : {}),
      })),
  };
  if (refusedChannel.test(channel ?? '') && !out.refusal)
    out.refusal = {
      code: 'forbidden',
      message: 'you may not create this part, or the API key lacks the scope of its operation',
    };
}

const list = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [];

function channelPreview(p: Part): NonNullable<PreviewPart['channel']> {
  return {
    name: p.name ?? '',
    kind: p.channelKind === 'public' ? 'public' : 'private',
    topic: p.topic ?? '',
    labels: list(p.labels),
    members: list(p.members),
    guests: list(p.guests),
    invites: true,
  };
}

/** The values with the names of the data sets and the direct conversation
 * applying creates, which a document's text shows as the zero id. */
function withCreated(d: (typeof shipped)[number], body: Application, p: Part) {
  const made = d.parts.filter((x) => x.kind !== 'channel' && x.as !== undefined);
  const names = made.map((x) => [
    x.as ?? '',
    p.kind === 'document' ? zero : { example: render(x.name ?? x.displayName, body.values) },
  ]);
  return { ...body.values, ...(Object.fromEntries(names) as Record<string, unknown>) };
}

function contentPreview(p: Part): Partial<PreviewPart> {
  if (p.kind === 'dataset')
    return {
      dataSet: {
        name: p.name ?? '',
        columns: p.columns ?? [],
        ...(p.keyColumn === undefined ? {} : { keyColumn: p.keyColumn }),
        audience: 'channel',
      },
    };
  if (p.kind !== 'document') return {};
  return {
    document: {
      ...(p.title === undefined ? {} : { title: p.title }),
      ...(p.section === undefined ? {} : { section: p.section }),
      markdown: p.markdown ?? '',
      writes: true,
    },
  };
}

/** The parameter a place is. */
const named = (place = '') => /^\{\{params\.(\w+)\}\}$/.exec(place)?.[1] ?? '';

/** A part once per channel of its `channels` parameter, which is that
 * channel in it: by its id as a place, by its name in a text. */
function perChannel(d: (typeof shipped)[number], part: Part, values: Record<string, unknown>) {
  const name = named(part.channelId);
  if (d.parameters?.find((p) => p.name === name)?.type !== 'channels')
    return [render(part, values) as Part];
  return list(values[name]).map((id) => {
    const channel = chat.channels.find((c) => c.id === id)?.name ?? id;
    const text = JSON.stringify(part).replaceAll(`{{params.${name}}}:`, `${channel}:`);
    const out = render(JSON.parse(text), { ...values, [name]: id }) as Part;
    return { ...out, name: (part.name ?? '').replace(`{{params.${name}}}`, channel) };
  });
}

/** The index of the channel part a part has as its place, if it is one. */
function channelPartOf(d: (typeof shipped)[number], i: number): number | undefined {
  const name = named(d.parts[i]?.channelId);
  const at = d.parts.findIndex((p) => p.as !== undefined && p.as === name);
  return at < 0 ? undefined : at;
}

function previewPart(p: Part, i: number, body: Application, inPart?: number): PreviewPart {
  const out: PreviewPart = { part: i, kind: p.kind, ...contentPreview(p) };
  if (p.kind === 'channel') out.channel = channelPreview(p);
  if (inPart !== undefined) out.channelPart = inPart;
  if (p.kind === 'agent') out.agent = assistantPreview(p, body);
  if (p.channelId !== undefined && p.scope !== 'person') out.channelId = p.channelId;
  if (p.kind === 'membership') out.alreadyMember = false;
  else if (chat.channels.some((c) => c.id === out.channelId && c.encrypted))
    out.refusal = { code: 'encrypted', message: 'the channel is end-to-end encrypted' };
  if (p.kind === 'workflow') addWorkflow(out, p);
  if (p.kind === 'skill')
    out.skill = { files: p.files ?? [], digest: 'sha256:mock', approves: true };
  return out;
}

export function preview(d: (typeof shipped)[number], body: Application) {
  const found = problems(body);
  const parts =
    found.length > 0
      ? []
      : d.parts
          .flatMap((p, i) => perChannel(d, p, withCreated(d, body, p)).map((part) => ({ part, i })))
          .sort((a, b) => order.indexOf(a.part.kind) - order.indexOf(b.part.kind))
          .map(({ part, i }) => previewPart(part, i, body, channelPartOf(d, i)));
  return {
    templateId: body.templateId,
    templateVersion: d.version,
    applicable: found.length === 0 && parts.every((p) => !p.refusal),
    problems: found,
    parts,
  };
}

/** A guest's invitation as createInvites answers it. */
function invitation(email: string) {
  const id = crypto.randomUUID();
  return {
    email,
    invite: {
      id,
      email,
      role: 'guest' as const,
      expiresAt: new Date(Date.now() + 24 * 60 * 60 * 1000).toISOString(),
      mailed: false,
      link: `https://aiyori.example/invite#${id}`,
    },
  };
}

export function appliedPart(
  p: PreviewPart,
  body: Application,
  created: Map<number, string>,
): Applied['parts'][number] {
  if (p.channel) {
    const { name, kind, topic, members, guests } = p.channel;
    const c = addChannel(name, me(), [me(), ...members], { kind, topic });
    created.set(p.part, c.id);
    return {
      part: p.part,
      kind: p.kind,
      id: c.id,
      created: true,
      ...(guests.length > 0 ? { uninvited: guests } : {}),
    };
  }
  const existing = p.kind === 'agent' ? body.agent.agentId : undefined;
  const place = p.channelPart === undefined ? p.channelId : created.get(p.channelPart);
  const id = existing ?? (p.kind === 'membership' ? place : undefined) ?? crypto.randomUUID();
  return {
    part: p.part,
    kind: p.kind,
    id,
    created: existing === undefined,
    ...(p.kind === 'skill' ? { approved: true } : {}),
  };
}

// removed is what removing does to a part: what applying created goes,
// a created assistant is disabled unless kept, a created channel archived
// only when asked, the rest stays.
function removed(p: Applied['parts'][number], query: URLSearchParams): Outcome {
  if (!p.created) return 'kept';
  if (p.kind === 'channel') return query.get('archiveChannels') === 'true' ? 'archived' : 'kept';
  if (p.kind !== 'agent') return 'removed';
  return query.get('keepAgent') === 'true' ? 'kept' : 'disabled';
}

// kept is what the applied template keeps of the answer: no address.
export function kept(a: Applied): Applied {
  const parts = a.parts.map((p) => {
    const copy = { ...p };
    delete copy.uninvited;
    return copy;
  });
  return { ...a, parts };
}

export const appliedHandlers = [
  http.post('/agent-template-previews', async ({ request, response }) => {
    const body = await request.json();
    const d = templateMock(body.templateId)?.definition;
    if (!d) return response('default').json(problem(404), { status: 404 });
    return response(200).json(preview(d, body));
  }),
  http.post('/applied-agent-templates', async ({ request, response }) => {
    const body = await request.json();
    const d = templateMock(body.templateId)?.definition;
    if (!d) return response('default').json(problem(404), { status: 404 });
    if (body.templateVersion !== d.version)
      return response('default').json(problem(409), { status: 409 });
    const p = preview(d, body);
    if (p.problems.length > 0) return response('default').json(problem(422), { status: 422 });
    if (!p.applicable) return response('default').json(problem(403), { status: 403 });
    const created = new Map<number, string>();
    const addresses = (d.parameters ?? []).filter((x) => x.type === 'addresses').map((x) => x.name);
    const applied: Applied = {
      id: crypto.randomUUID(),
      templateId: body.templateId,
      source: templateMock(body.templateId)?.source ?? 'shipped',
      templateVersion: d.version,
      values: Object.fromEntries(
        Object.entries(body.values).filter(([name]) => !addresses.includes(name)),
      ),
      appliedBy: me(),
      ...(body.agent.owner === 'organization' ? {} : { ownerId: me() }),
      appliedAt: new Date().toISOString(),
      parts: p.parts.map((part) => appliedPart(part, body, created)),
    };
    for (const [i, part] of p.parts.entries()) {
      const made = applied.parts[i];
      if (made) state.written.set(keyOf(made), contentOf(part));
    }
    state.applied.unshift(kept(applied));
    mockRealtime.emit(`user:${me()}`, {
      type: 'applied-agent-template.changed',
      appliedId: applied.id,
    });
    return response(201).json(applied);
  }),
  http.get('/applied-agent-templates', ({ response }) =>
    response(200).json({ items: state.applied }),
  ),
  http.get('/applied-agent-templates/{appliedId}', ({ params, response }) => {
    const a = state.applied.find((x) => x.id === params.appliedId);
    return a ? response(200).json(a) : response('default').json(problem(404), { status: 404 });
  }),
  http.post(
    '/applied-agent-templates/{appliedId}/guest-invitations',
    async ({ params, request, response }) => {
      const { channels } = await request.json();
      const a = state.applied.find((x) => x.id === params.appliedId);
      const rooms = channels.map(({ part }) =>
        a?.parts.find((p) => p.part === part && p.kind === 'channel'),
      );
      if (rooms.includes(undefined)) return response('default').json(problem(404), { status: 404 });
      // One invitation per address, for all its channels.
      const items = new Map(
        channels.flatMap((c) => c.addresses).map((address) => [address, invitation(address)]),
      );
      for (const [i, room] of rooms.entries()) {
        const ids = (channels[i]?.addresses ?? []).flatMap((x) => items.get(x)?.invite.id ?? []);
        if (room) room.invitationIds = [...(room.invitationIds ?? []), ...ids];
      }
      return response(200).json({ items: [...items.values()] });
    },
  ),
  http.delete('/applied-agent-templates/{appliedId}', ({ params, request, response }) => {
    const a = state.applied.find((x) => x.id === params.appliedId);
    if (!a) return response('default').json(problem(404), { status: 404 });
    const query = new URL(request.url).searchParams;
    state.applied = state.applied.filter((x) => x !== a);
    mockRealtime.emit(`user:${me()}`, {
      type: 'applied-agent-template.changed',
      appliedId: a.id,
    });
    return response(200).json({
      appliedId: a.id,
      parts: a.parts.map((p) => ({
        part: p.part,
        kind: p.kind,
        id: p.id,
        outcome: removed(p, query),
      })),
    });
  }),
];

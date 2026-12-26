// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { me } from '../../chat/mocks/chatState';
import { appliedPart, contentOf, kept, keyOf, preview, state } from './applied';
import type { shipped } from './templates';
import { templateMock } from './written';

type Applied = components['schemas']['AppliedAgentTemplate'];
type AppliedPart = Applied['parts'][number];
type Application = components['schemas']['AgentTemplateApplication'];
type Template = (typeof shipped)[number];
type Update = components['schemas']['AppliedAgentTemplateUpdate'];
type UpdatePart = components['schemas']['AppliedAgentTemplateUpdatePart'];
type UpdateState = components['schemas']['AppliedAgentTemplateUpdateState'];
type Touched = 'edited' | 'gone' | 'hidden';

// Updating an applied template. The mock matches parts by their kind, in
// order, and keeps no content of what they created: a test says what
// became of a part (touchApplied) and what the template says next
// (shipNext).

const mock = { next: new Map<string, Template>(), touched: new Map<string, Touched>() };

/** Starts over after each test. */
export function resetUpdatesMock() {
  mock.next.clear();
  mock.touched.clear();
}

/** Makes change the next version of the template id. */
export function shipNext(id: string, change: (d: Template) => Template) {
  const d = current(id);
  if (d) mock.next.set(id, { ...change(d), id, version: d.version + 1 });
}

/** Says that someone edited or removed an applied part, or that the
 * signed-in person may not see it. */
export function touchApplied(part: AppliedPart, how: Touched) {
  mock.touched.set(keyOf(part), how);
}

const current = (id: string) => mock.next.get(id) ?? templateMock(id)?.definition;

const addressesOf = (d: Template) =>
  (d.parameters ?? []).filter((p) => p.type === 'addresses').map((p) => p.name);

/** The request a is rendered with anew: its values, no guest's address and
 * the channels it created by their name in the template. */
function application(a: Applied, d: Template, body: Update): Application {
  const agent = a.parts.find((p) => p.kind === 'agent');
  const none = Object.fromEntries(addressesOf(d).map((name) => [name, [] as string[]]));
  const rooms = a.parts
    .filter((p) => p.kind === 'channel')
    .map((p) => [d.parts[p.part]?.as ?? '', p.id] as const);
  return {
    templateId: a.templateId,
    templateVersion: d.version,
    values: { ...none, ...a.values, ...body.values, ...Object.fromEntries(rooms) },
    agent:
      agent && !agent.created
        ? { agentId: agent.id }
        : { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
  };
}

function stateOf(was: AppliedPart | undefined, after: UpdatePart['after']): UpdateState {
  if (!was) return 'added';
  const touched = mock.touched.get(keyOf(was));
  if (touched) return touched;
  if (!was.created || was.kind === 'membership') return 'same';
  const now = JSON.stringify(state.written.get(keyOf(was)));
  return now === JSON.stringify(contentOf(after)) ? 'same' : 'changed';
}

function writes(is: UpdateState, was: AppliedPart | undefined, body: Update): boolean {
  if (is === 'edited') return (body.overwrite ?? []).includes(was?.id ?? '');
  if (is === 'gone') return was?.kind !== 'channel' && (body.restore ?? []).includes(was?.id ?? '');
  return is === 'added' || is === 'changed';
}

function updatePreview(a: Applied, d: Template, body: Update) {
  const { problems, parts } = preview(d, application(a, d, body));
  const left = [...a.parts];
  const compared = parts.map((after): UpdatePart => {
    const at = left.findIndex((p) => p.kind === after.kind);
    const was = at < 0 ? undefined : left.splice(at, 1)[0];
    const is = stateOf(was, after);
    const now = was && state.written.get(keyOf(was));
    return {
      ...(was ? { id: was.id } : {}),
      state: is,
      writes: writes(is, was, body),
      ...(now && (is === 'changed' || is === 'edited') ? { now } : {}),
      after,
    };
  });
  const removed = problems.length > 0 ? [] : left;
  return {
    appliedId: a.id,
    templateId: a.templateId,
    fromVersion: a.templateVersion,
    templateVersion: d.version,
    applicable: problems.length === 0 && compared.every((p) => !p.writes || !p.after.refusal),
    problems,
    parts: [
      ...compared,
      ...removed.map((p): UpdatePart => {
        const hidden = mock.touched.get(keyOf(p)) === 'hidden';
        return {
          id: p.id,
          state: hidden ? 'hidden' : 'removed',
          writes: p.created && !hidden,
          after: { part: p.part, kind: p.kind },
        };
      }),
    ],
  };
}

/** Whether every part the request names is still in the state it names. */
function holds(p: ReturnType<typeof updatePreview>, body: Update): boolean {
  const are = (ids: string[] | undefined, is: UpdateState) =>
    (ids ?? []).every((id) => p.parts.some((part) => part.id === id && part.state === is));
  return (
    body.templateVersion === p.templateVersion &&
    are(body.overwrite, 'edited') &&
    are(body.restore, 'gone')
  );
}

function update(
  a: Applied,
  d: Template,
  body: Update,
  p: ReturnType<typeof updatePreview>,
): Applied {
  const request = application(a, d, body);
  const created = new Map<number, string>();
  const parts = p.parts.flatMap((part): AppliedPart[] => {
    const was = a.parts.find((x) => x.id === part.id && x.kind === part.after.kind);
    if (part.state === 'removed') return [];
    const fresh = part.state === 'added' || (part.state === 'gone' && part.writes);
    if (!was || fresh) {
      const made = appliedPart(part.after, request, created);
      state.written.set(keyOf(made), contentOf(part.after));
      return [made];
    }
    if (part.writes) {
      state.written.set(keyOf(was), contentOf(part.after));
      mock.touched.delete(keyOf(was));
    }
    return [{ ...was, part: part.after.part }];
  });
  const values = Object.entries({ ...a.values, ...body.values }).filter(
    ([name]) => !addressesOf(d).includes(name),
  );
  return { ...a, templateVersion: d.version, values: Object.fromEntries(values), parts };
}

/** An applied template and its template now. */
function named(id: unknown) {
  const a = state.applied.find((x) => x.id === id);
  const d = a && current(a.templateId);
  return d ? { a, d } : undefined;
}

export const updateHandlers = [
  http.post(
    '/applied-agent-templates/{appliedId}/update-previews',
    async ({ params, request, response }) => {
      const found = named(params.appliedId);
      if (!found) return response('default').json(problem(404), { status: 404 });
      return response(200).json(updatePreview(found.a, found.d, await request.json()));
    },
  ),
  http.post(
    '/applied-agent-templates/{appliedId}/updates',
    async ({ params, request, response }) => {
      const found = named(params.appliedId);
      if (!found) return response('default').json(problem(404), { status: 404 });
      const { a, d } = found;
      const body = await request.json();
      const p = updatePreview(a, d, body);
      if (!holds(p, body)) return response('default').json(problem(409), { status: 409 });
      if (p.problems.length > 0) return response('default').json(problem(422), { status: 422 });
      if (!p.applicable) return response('default').json(problem(403), { status: 403 });
      const next = update(a, d, body, p);
      state.applied = state.applied.map((x) => (x === a ? kept(next) : x));
      mockRealtime.emit(`user:${me()}`, {
        type: 'applied-agent-template.changed',
        appliedId: a.id,
      });
      return response(200).json(next);
    },
  ),
];

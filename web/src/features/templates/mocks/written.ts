// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The gallery's mock: the shipped templates the policy offers, the
// written ones, a draft and the policy itself. The person signed in is
// the author of what the mock stores and an admin.
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem, versionStale } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';
import { mockRealtime } from '../../../mocks/realtime';
import { me } from '../../chat/mocks/chatState';
import { shipped } from './templates';

type Definition = components['schemas']['AgentTemplateDefinition'];
type Written = components['schemas']['AgentTemplate'];
type Policy = components['schemas']['AgentTemplatePolicy'];

function summary({ definition, ...t }: Written): components['schemas']['AgentTemplateSummary'] {
  const listed = { ...t, texts: definition.texts };
  delete listed.updatedAt;
  return listed;
}
const shippedTemplate = (d: Definition): Written => ({
  id: d.id,
  version: d.version,
  source: 'shipped',
  definition: d,
});

const defaults = (): Policy => ({
  version: 0,
  apply: 'everyone',
  writePerson: 'everyone',
  writeWorkspace: 'everyone',
  hidden: [],
  limits: { perPerson: 50, workspace: 500, definitionBytes: 262144, parts: 30, channels: 10 },
  ceilings: { perPerson: 500, workspace: 5000, definitionBytes: 262144, parts: 30, channels: 10 },
  shipped: shipped.map((d) => summary(shippedTemplate(d))),
});

const state = {
  written: [] as Written[],
  /** Newer versions of shipped templates than the app has. */
  next: new Map<string, Definition>(),
  policy: defaults(),
};

export function resetWrittenMock() {
  state.written = [];
  state.next.clear();
  state.policy = defaults();
}

/** Stores a written template, for a test or the demo, and returns it. */
export function writeTemplateMock(over: Partial<Written> & { definition: Definition }): Written {
  const written: Written = {
    id: crypto.randomUUID(),
    version: 1,
    source: 'written',
    scope: 'workspace',
    manageable: true,
    updatedAt: new Date().toISOString(),
    ...over,
  };
  state.written.unshift(written);
  return written;
}

/** Ships change as the next version of the shipped template id. */
export function shipNext(id: string, change: (d: Definition) => Definition) {
  const d = templateMock(id)?.definition;
  if (d) state.next.set(id, { ...change(d), id, version: d.version + 1 });
}

/** Another admin changes the policy meanwhile, by default nothing but its version. */
export function setTemplatePolicyMock(over: Partial<Policy> = {}) {
  state.policy = { ...state.policy, ...over, version: state.policy.version + 1 };
}

const offered = () =>
  shipped
    .filter((d) => !state.policy.hidden.includes(d.id))
    .map((d) => shippedTemplate(state.next.get(d.id) ?? d));

/** A template the gallery offers. */
export const templateMock = (id: string): Written | undefined =>
  [...offered(), ...state.written].find((t) => t.id === id);

/** Says that a template changed, to those who see it. */
const announce = ({ id, scope }: Written) => {
  mockRealtime.emit(scope === 'person' ? `user:${me()}` : 'directory', {
    type: 'agent-template.changed',
    templateId: id,
  });
};

// The body holds a definition as any JSON object; the server checks it.
const asDefinition = (definition: object, version: number) =>
  ({ ...definition, version }) as Definition;

const drafted = (language: 'en' | 'de' | 'es'): Definition => ({
  id: 'agent',
  version: 1,
  texts: {
    [language]: { title: 'Agent', summary: 'Agent', parameters: { channel: 'Channel' } },
  },
  parameters: [{ name: 'channel', type: 'channel', example: 'Channel' }],
  parts: [
    { kind: 'agent', displayName: 'Agent', instructions: 'Answer questions.' },
    { kind: 'membership', channelId: '{{params.channel}}' },
  ],
});

export const writtenHandlers = [
  http.get('/agent-templates', ({ query, response }) =>
    response(200).json({
      ...pageInOrder([...offered(), ...state.written].map(summary), (s) => s.id, query),
      viewer: { mayApply: true, mayWritePerson: true, mayWriteWorkspace: true },
    }),
  ),
  http.post('/agent-templates', async ({ request, response }) => {
    const { scope, definition } = await request.json();
    const written = writeTemplateMock({
      scope,
      authorId: me(),
      definition: asDefinition(definition, 1),
    });
    announce(written);
    return response(201).json(written);
  }),
  http.get('/agent-templates/{templateId}', ({ params, response }) => {
    const found = templateMock(params.templateId);
    return found
      ? response(200).json(found)
      : response('default').json(problem(404), { status: 404 });
  }),
  http.put('/agent-templates/{templateId}', async ({ params, request, response }) => {
    const body = await request.json();
    const found = state.written.find((t) => t.id === params.templateId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    if (found.version !== body.version)
      return response('default').json(versionStale(), { status: 409 });
    found.version += 1;
    if (body.scope) found.scope = body.scope;
    found.definition = asDefinition(body.definition, found.version);
    found.updatedAt = new Date().toISOString();
    announce(found);
    return response(200).json(found);
  }),
  http.delete('/agent-templates/{templateId}', ({ params, response }) => {
    const at = state.written.findIndex((t) => t.id === params.templateId);
    if (at < 0) return response('default').json(problem(404), { status: 404 });
    state.written.splice(at, 1).forEach(announce);
    return response(204).empty();
  }),
  http.post('/agent-template-drafts', async ({ request, response }) =>
    response(200).json({ definition: drafted((await request.json()).language) }),
  ),
  http.get('/agent-template-policy', ({ response }) => response(200).json(state.policy)),
  http.put('/agent-template-policy', async ({ request, response }) => {
    const body = await request.json();
    if (body.version !== state.policy.version)
      return response('default').json(versionStale(), { status: 409 });
    state.policy = {
      ...state.policy,
      ...body,
      version: body.version + 1,
      updatedAt: new Date().toISOString(),
    };
    return response(200).json(state.policy);
  }),
];

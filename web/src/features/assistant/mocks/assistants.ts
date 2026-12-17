// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { keyedProviders, resetBillingMock } from './billing';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { resetConnectorMock } from '../../connectors/mocks/connectors';
import { resetSkillMock } from './skills';
import { problem } from '../../../mocks/problem';

type Assistant = components['schemas']['Assistant'];
type User = components['schemas']['User'];

// Assistants in memory, for `pnpm dev:mock` and the tests. The caller is
// the identity mock's signed-in person, an admin; `mockMe` tells who that
// is without importing the identity mock, which imports this one.
const at = '2026-11-20T09:00:00Z';
const ada = '0193a5d0-0000-7000-8000-000000000001';
const bob = '0193a5d0-0000-7000-8000-000000000002';

const models = [
  { provider: 'anthropic', id: 'claude-sonnet-5-5', label: 'Claude Sonnet 5.5', priced: true },
  { provider: 'anthropic', id: 'claude-opus-5-5', label: 'Claude Opus 5.5', priced: true },
  { provider: 'anthropic', id: 'claude-haiku-5', label: 'Claude Haiku 5', priced: true },
  { provider: 'openai', id: 'gpt-6', label: 'GPT-6', priced: false },
];

/** The embedding models of the workspace search (purpose=search). */
const embedders = [
  {
    provider: 'openai',
    id: 'text-embedding-3-small',
    label: 'Text Embedding 3 Small',
    priced: true,
  },
  {
    provider: 'openai',
    id: 'text-embedding-3-large',
    label: 'Text Embedding 3 Large',
    priced: true,
  },
];

/** A saved version of an assistant's settings, as listAssistantVersions shows it. */
export interface SavedVersion {
  version: number;
  provider: string;
  model: string;
  instructions: string;
  browser: boolean;
  workspace: boolean;
  web: boolean;
  createdAt: string;
}

const state = {
  assistants: [] as Assistant[],
  versions: new Map<string, SavedVersion[]>(),
  next: 1,
};

/** Keeps the assistant's current settings as a saved version. */
function saveVersion(a: Assistant) {
  const { version, provider, model, instructions, browser, workspace, web, updatedAt } = a;
  state.versions.set(a.id, [
    { version, provider, model, instructions, browser, workspace, web, createdAt: updatedAt },
    ...(state.versions.get(a.id) ?? []),
  ]);
}

/** An assistant's saved versions, newest first. */
export function mockVersions(assistantId: string): SavedVersion[] {
  return state.versions.get(assistantId) ?? [];
}

/** One assistant, or undefined. */
export function mockAssistant(assistantId: string): Assistant | undefined {
  return state.assistants.find((a) => a.id === assistantId);
}

const assistant = (
  id: string,
  displayName: string,
  initials: string,
  rest: Partial<Assistant>,
) => ({
  id: `0193a5d0-0000-7000-8000-0000000000${id}`,
  displayName,
  initials,
  provider: 'anthropic',
  model: 'claude-sonnet-5-5',
  instructions: '',
  createdAt: at,
  updatedAt: at,
  disabled: false,
  version: 1,
  default: false,
  browser: false,
  workspace: false,
  web: false,
  connectorLimit: { limited: false, connectors: [] },
  ...rest,
});

/** A limit as the server keeps it: each connector once, none unless
 * limited. */
function limitOf(l: Assistant['connectorLimit'] | undefined): Assistant['connectorLimit'] {
  return l?.limited
    ? { limited: true, connectors: [...new Set(l.connectors)] }
    : { limited: false, connectors: [] };
}

/** Starts over, skills and billing included, with the organization's release helper (the default for
 * people without their own), Ada's research aid and Bob's own assistant;
 * resetIdentityMock calls it. */
export function resetAssistantMock() {
  resetBillingMock();
  resetSkillMock();
  resetConnectorMock();
  state.next = 1;
  state.assistants = [
    assistant('e1', 'Release Helper', 'RH', {
      default: true,
      instructions:
        'You help the engineering team release Aiyori. Answer briefly and link to the operations guide.',
    }),
    assistant('e2', 'Research Aid', 'RA', {
      ownerId: ada,
      model: 'claude-opus-5-5',
      instructions: 'Summarise what I ask about in five bullet points.',
    }),
    assistant('e3', "Bob's Notes", 'BN', { ownerId: bob }),
  ];
  state.versions.clear();
  state.assistants.forEach(saveVersion);
}
resetAssistantMock();

/** The assistants as accounts, for the directory and the admin's list. */
export function assistantAccounts(): User[] {
  return state.assistants.map(({ id, displayName, initials, ownerId, createdAt, disabled }) => ({
    id,
    kind: 'assistant',
    runtime: 'hosted',
    displayName,
    initials,
    ...(ownerId === undefined ? {} : { ownerId }),
    role: 'member',
    createdAt,
    disabled,
  }));
}

/** Who answers a person's slash commands: their own enabled assistant
 * (the default they marked, else the oldest), else the organization's
 * enabled default. */
export function mockCommandAssistant(personId: string): Assistant | undefined {
  const enabled = state.assistants.filter((a) => !a.disabled);
  const own = enabled
    .filter((a) => a.ownerId === personId)
    .sort((a, b) => a.createdAt.localeCompare(b.createdAt));
  if (own.length > 0) return own.find((a) => a.default) ?? own[0];
  return enabled.find((a) => a.ownerId === undefined && a.default);
}

const commandsChanged = () => {
  mockRealtime.emit('public-channels', { type: 'commands.changed' });
};

/** The organization's release helper, which writes in #engineering. */
export function mockReleaseHelper(): Assistant | undefined {
  return state.assistants[0];
}

const notFound = { status: 404 as const };
const invalid = { status: 422 as const };
const known = (provider: string, model: string) =>
  models.some((m) => m.provider === provider && m.id === model);

/** Whether a change names a model of the provider it names or keeps. */
function modelKept(change: { provider?: string; model?: string }, current?: Assistant) {
  const model = change.model ?? current?.model ?? '';
  return known(change.provider ?? current?.provider ?? '', model);
}

function initialsOf(name: string) {
  return (
    name
      .split(/\s+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((part) => part[0]?.toUpperCase() ?? '')
      .join('') || '?'
  );
}

const behavior = ['provider', 'model', 'instructions', 'browser', 'workspace', 'web'] as const;

function behaviorChanged(current: Assistant, body: Partial<Assistant>): boolean {
  return behavior.some((k) => body[k] !== undefined && body[k] !== current[k]);
}

/** What a PATCH changes, as the server stores it: only what changes
 * behavior saves a version, the limit is kept normalized, and empty
 * initials are the name's. */
function changeOf(
  body: Partial<Omit<Assistant, 'initials'>> & { initials?: string },
  current: Assistant | undefined,
): Partial<Assistant> {
  const counted = current !== undefined && behaviorChanged(current, body);
  const { connectorLimit, ...rest } = body;
  const change: Partial<Assistant> = {
    ...rest,
    ...(connectorLimit ? { connectorLimit: limitOf(connectorLimit) } : {}),
    version: (current?.version ?? 0) + (counted ? 1 : 0),
  };
  const name = body.displayName ?? current?.displayName;
  if (body.initials !== undefined)
    change.initials = (body.initials || initialsOf(name ?? '')).toUpperCase();
  return change;
}

function update(id: string, change: Partial<Assistant>): Assistant | undefined {
  const index = state.assistants.findIndex((a) => a.id === id);
  const current = state.assistants[index];
  if (!current) return undefined;
  // One default per owner: marking one clears the one before.
  if (change.default === true)
    for (const a of state.assistants) if (a.ownerId === current.ownerId) a.default = false;
  if (change.default !== undefined || change.disabled !== undefined) commandsChanged();
  const next = { ...current, ...change, updatedAt: new Date().toISOString() };
  state.assistants[index] = next;
  if (next.version !== current.version) saveVersion(next);
  return next;
}

export const assistantHandlers = [
  http.get('/assistant-models', ({ query, response }) =>
    response(200).json({
      items: (query.get('purpose') === 'search' ? embedders : models).map((m) => ({
        ...m,
        keyed: keyedProviders().has(m.provider),
      })),
    }),
  ),
  // The caller is an admin, so they see every assistant.
  http.get('/assistants', ({ response }) =>
    response(200).json({
      items: [...state.assistants].sort((a, b) => a.displayName.localeCompare(b.displayName)),
    }),
  ),
  http.post('/assistants', async ({ request, response }) => {
    const body = await request.json();
    if (!known(body.provider, body.model) || body.displayName.trim() === '')
      return response('default').json(problem(422), invalid);
    const created: Assistant = {
      id: `0193a5d0-0000-7000-8000-0000000001${String(state.next++).padStart(2, '0')}`,
      displayName: body.displayName.trim(),
      initials: (body.initials ?? initialsOf(body.displayName)).toUpperCase(),
      ...(body.owner === 'me' ? { ownerId: ada } : {}),
      provider: body.provider,
      model: body.model,
      instructions: body.instructions?.trim() ?? '',
      createdAt: new Date().toISOString(),
      updatedAt: new Date().toISOString(),
      disabled: false,
      version: 1,
      default: false,
      browser: body.browser ?? false,
      workspace: body.workspace ?? false,
      web: body.web ?? false,
      connectorLimit: limitOf(body.connectorLimit),
    };
    state.assistants.push(created);
    saveVersion(created);
    commandsChanged();
    mockRealtime.emit('public-channels', { type: 'assistants.changed' });
    return response(201).json(created);
  }),
  http.get('/assistants/{assistantId}', ({ params, response }) => {
    const found = state.assistants.find((a) => a.id === params.assistantId);
    return found ? response(200).json(found) : response('default').json(problem(404), notFound);
  }),
  http.patch('/assistants/{assistantId}', async ({ params, request, response }) => {
    const body = await request.json();
    const current = state.assistants.find((a) => a.id === params.assistantId);
    if (!modelKept(body, current)) return response('default').json(problem(422), invalid);
    if (current && body.version !== undefined && body.version !== current.version)
      return response('default').json(problem(409), { status: 409 as const });
    const changed = update(params.assistantId, changeOf(body, current));
    mockRealtime.emit('public-channels', {
      type: 'assistants.changed',
      assistantId: params.assistantId,
    });
    return changed ? response(200).json(changed) : response('default').json(problem(404), notFound);
  }),
  http.post('/assistants/{assistantId}/disable', ({ params, response }) => {
    const changed = update(params.assistantId, { disabled: true });
    return changed ? response(200).json(changed) : response('default').json(problem(404), notFound);
  }),
  http.post('/assistants/{assistantId}/enable', ({ params, response }) => {
    const changed = update(params.assistantId, { disabled: false });
    return changed ? response(200).json(changed) : response('default').json(problem(404), notFound);
  }),
];

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockServiceAccountCreation } from '../../workspace/mocks/workspace';

type ApiKey = components['schemas']['ApiKey'];
type User = components['schemas']['User'];

// Keys and outside agents in memory (the accounts of provisioning connections too), for `pnpm dev:mock` and the tests.
const state = {
  keys: new Map<string, ApiKey[]>(),
  accounts: [] as User[],
  next: 1,
};

/** Forgets every key and account; resetIdentityMock calls it. */
export function resetKeyMock() {
  state.keys.clear();
  state.accounts = [];
  state.next = 1;
}

export function serviceAccounts(): User[] {
  return state.accounts;
}

/** Whether id is a provisioning connection's account, whose key
 * is the connection's (docs/explanation/provisioning.md). */
const connections = (id: string) => state.accounts.some((a) => a.id === id && a.scimConnection);
const connectionsKey = () =>
  problem(
    409,
    "the account is a provisioning (SCIM) connection's; its token comes from rotateScimToken",
  );

const me = 'me';
// Their own range, apart from the accounts' ids in identity.ts and the
// integration accounts' (Deploy bot), which count up in a000.
const uuid = () => `0193a5d0-0000-7000-a100-${String(state.next++).padStart(12, '0')}`;

function issue(owner: string, body: components['schemas']['ApiKeyRequest']) {
  const id = uuid();
  const key: ApiKey = {
    id,
    name: body.name,
    prefix: `aiyori_${id.slice(0, 8)}`,
    scopes: body.scopes,
    ...(body.channels ? { channels: body.channels } : {}),
    createdAt: '2026-11-27T09:00:00Z',
    expiresAt: body.expiresAt ?? '2027-02-25T09:00:00Z',
  };
  state.keys.set(owner, [key, ...(state.keys.get(owner) ?? [])]);
  return { key, token: `aiyori_${id}_mocksecret` };
}

function revoke(owner: string, keyId: string) {
  state.keys.set(
    owner,
    (state.keys.get(owner) ?? []).filter((k) => k.id !== keyId),
  );
}

const everyone = ['admin', 'member', 'compliance', 'guest'] as const;

/** The server's scopes in its shape: an area's read and write, its group
 * (the tag's x-scope-group), the roles that may carry it. */
const mockScopes = [
  ['identity', 'conversations', 'Accounts, passkeys, invitations and sessions.'],
  ['chat', 'conversations', 'Channels, direct conversations, their members and messages.'],
  ['notifications', 'conversations', 'Notifications, their preferences and the inbox.'],
  ['assistant', 'integrations', 'AI assistants and their private answers.'],
  ['template', 'integrations', 'Assistant templates and the check of a definition.'],
  ['holds', 'administration', 'Legal holds and their exports.'],
]
  .flatMap(([area = '', group = '', description = '']) =>
    (['read', 'write'] as const).map((level) => ({
      scope: `${area}:${level}`,
      description,
      area,
      level,
      group: group as 'conversations' | 'integrations' | 'administration',
      roles: area === 'holds' ? ['compliance' as const] : [...everyone],
    })),
  )
  // Deciding an assistant's calls only changes, and no preset grants it.
  .concat([
    {
      scope: 'assistant-confirmation:write',
      description: "Deciding the assistants' tool calls that wait for the person who asked.",
      area: 'assistant-confirmation',
      level: 'write' as const,
      group: 'integrations' as const,
      roles: [...everyone],
    },
  ])
  .concat(
    // An area's admin scopes, an admin's only; the audit log only
    // reads, channels and retention only change.
    (
      [
        ['identity', 'read'],
        ['identity', 'write'],
        ['chat', 'write'],
        ['audit', 'read'],
        ['compliance', 'write'],
      ] as const
    ).map(([area, level]) => ({
      scope: `${area}:admin-${level}`,
      description: `The admin rights in ${area}.`,
      area,
      level,
      group: 'administration' as const,
      roles: ['admin' as const],
    })),
  );

/** A person's own outside agents at most, enabled and in all, as on the server. */
const maxPersonal = 5;
const maxOwned = 25;

/** Why one more of ownerId's own is refused, as on the server, if it is. */
function tooMany(ownerId: string): string | undefined {
  const owned = state.accounts.filter((a) => a.ownerId === ownerId);
  if (owned.length >= maxOwned)
    return `at most ${String(maxOwned)} agents of your own in all; ask an admin`;
  if (owned.filter((a) => !a.disabled).length >= maxPersonal)
    return `at most ${String(maxPersonal)} enabled agents of your own; disable one first`;
  return undefined;
}

export const apiKeyHandlers = [
  http.get('/api-key-scopes', ({ response }) =>
    response(200).json({
      items: mockScopes,
    }),
  ),
  http.get('/me/api-keys', ({ response }) =>
    response(200).json({ items: state.keys.get(me) ?? [] }),
  ),
  http.post('/me/api-keys', async ({ request, response }) =>
    response(201).json(issue(me, await request.json())),
  ),
  http.delete('/me/api-keys/{keyId}', ({ params, response }) => {
    revoke(me, params.keyId);
    return response(204).empty();
  }),
  http.get('/agents/{agentId}/api-keys', ({ params, response }) =>
    connections(params.agentId)
      ? response('default').json(connectionsKey(), { status: 409 })
      : response(200).json({ items: state.keys.get(params.agentId) ?? [] }),
  ),
  http.post('/agents/{agentId}/api-keys', async ({ params, request, response }) =>
    connections(params.agentId)
      ? response('default').json(connectionsKey(), { status: 409 })
      : response(201).json(issue(params.agentId, await request.json())),
  ),
  http.delete('/agents/{agentId}/api-keys/{keyId}', ({ params, response }) => {
    if (connections(params.agentId))
      return response('default').json(connectionsKey(), { status: 409 });
    revoke(params.agentId, params.keyId);
    return response(204).empty();
  }),
];

/** Creates an outside agent as createAgent does: one's own (a member)
 * where the workspace lets the caller, the organization's with its role
 * for an admin; a problem for what the server refuses. */
export function mockCreateExternal(
  caller: User,
  body: components['schemas']['AgentRequest'],
): User | { status: 400 | 403 | 409; detail: string } {
  const admin = caller.role === 'admin';
  const personal = body.owner === 'me';
  if (caller.role === 'guest' || (!personal && !admin))
    return { status: 403, detail: 'not allowed' };
  if (personal && body.role === 'admin')
    return { status: 400, detail: "role: a person's agent is a member" };
  if (personal && !admin && mockServiceAccountCreation() === 'admins')
    return { status: 403, detail: 'not allowed' };
  const full = personal ? tooMany(caller.id) : undefined;
  if (full) return { status: 409, detail: full };
  const account: User = {
    id: uuid(),
    kind: 'agent',
    runtime: 'external',
    displayName: body.displayName,
    role: body.role ?? 'member',
    createdAt: '2026-11-27T09:00:00Z',
    disabled: false,
    ...(personal ? { ownerId: caller.id } : {}),
  };
  state.accounts.push(account);
  return account;
}

/** Disables or enables an outside agent; disabling ends its keys.
 * Undefined for none. */
export function mockSetExternalDisabled(id: string, disabled: boolean): User | undefined {
  const account = state.accounts.find((a) => a.id === id && a.kind === 'agent');
  if (!account) return undefined;
  account.disabled = disabled;
  if (disabled) state.keys.delete(account.id);
  return account;
}

/** Renames an outside agent; undefined for none. */
export function mockRenameExternal(id: string, displayName: string): User | undefined {
  const account = state.accounts.find((a) => a.id === id && a.kind === 'agent');
  if (account) account.displayName = displayName;
  return account;
}

/** Lets an MCP client act as an outside agent of owner's own (docs/explanation/mcp-oauth.md):
 * the account named, or a new one, gets a grant listed with its keys. */
export function connectTool(
  owner: string,
  client: NonNullable<ApiKey['client']>,
  approval: components['schemas']['OAuthApproval'],
): { key: ApiKey; account: string } {
  let account = state.accounts.find((a) => a.id === approval.agentId && a.ownerId === owner);
  if (!account) {
    account = {
      id: uuid(),
      kind: 'agent',
      runtime: 'external',
      displayName: approval.newAgent ?? client.name,
      role: 'member',
      createdAt: '2026-11-27T09:00:00Z',
      disabled: false,
      ownerId: owner,
    };
    state.accounts.push(account);
  }
  const { key } = issue(account.id, {
    name: client.name,
    scopes: approval.scopes,
    ...(approval.channels ? { channels: approval.channels } : {}),
    ...(approval.expiresAt ? { expiresAt: approval.expiresAt } : {}),
  });
  key.client = client;
  key.prefix = `aiyori_oat_${key.id.slice(0, 8)}`;
  return { key, account: account.id };
}

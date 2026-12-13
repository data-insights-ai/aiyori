// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { resetKeyMock, serviceAccounts } from './apiKeys';
import { assistantAccounts, resetAssistantMock } from '../../assistant/mocks/assistants';
import { takeConnectorSignIn } from '../../connectors/mocks/connectors';
import { generatedPeople, searchPeople } from '../../people/mocks/people';
import { integrationAccounts } from '../../integrations/mocks/integrationAccounts';
import { mockRealtime } from '../../../mocks/realtime';
import { handOver, sessionKey, takeHandover, type SessionHandover } from '../../../mocks/nextLoad';
import { keysetPage } from '../../../mocks/keyset';
import { mockIsDemo, mockLink, resetSignOnMock } from './signOn';
import { problem } from '../../../mocks/problem';

type User = components['schemas']['User'];
type Session = components['schemas']['Session'];

// An in-memory account system, so the pages work in `pnpm dev:mock` and in
// the browser tests: join with the token "mock-invite", sign out, sign in.
// The options are real WebAuthn JSON, so a browser (or Playwright's virtual
// authenticator) creates and uses a real passkey; the mock accepts any.
const ada: User = {
  id: '0193a5d0-0000-7000-8000-000000000001',
  kind: 'person',
  email: 'ada@example.org',
  emailConfirmed: true,
  displayName: 'Ada Admin',
  role: 'admin',
  createdAt: '2026-11-27T09:00:00Z',
  disabled: false,
};

const firefoxOnLinux = 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0';
const safariOnIPhone =
  'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1';

const state = {
  signedIn: false,
  user: ada,
  sessions: [] as Session[],
  disabled: new Set<string>(),
  roles: new Map<string, User['role']>(),
  guestUntil: new Map<string, string>(),
  deleted: new Set<string>(),
  // Names an admin changed, and what an identity provider manages, by account.
  names: new Map<string, string>(),
  managed: new Map<string, Pick<User, 'managedBy' | 'titleManaged'>>(),
};

const bob: User = {
  ...ada,
  id: '0193a5d0-0000-7000-8000-000000000002',
  email: 'bob@example.org',
  displayName: 'Bob',
  role: 'member',
};

const person = (n: string, displayName: string, email: string): User => ({
  ...bob,
  id: `0193a5d0-0000-7000-8000-00000000000${n}`,
  displayName,
  email,
});
const carla = person('3', 'Carla Reyes', 'carla@example.org');
// Devika registered with a link a member was handed: her address is
// unconfirmed (emailConfirmed).
const devika: User = { ...person('4', 'Devika Rao', 'devika@example.org'), emailConfirmed: false };
// Gus joins with the token "mock-guest-invite": a guest in #design until
// the end of 2027 (ADR 0019).
const gus: User = {
  ...person('9', 'Gus Guest', 'gus@partner.example'),
  role: 'guest',
  guestUntil: '2027-12-31T23:59:59Z',
};

/** The people the mock knows: the signed-in person first, then Ada when a
 * guest signed in, Bob, Carla and Devika. */
export function mockAccounts(): User[] {
  const others = state.user.id === ada.id ? [] : [ada];
  return [state.user, ...others, bob, carla, devika].map(named);
}

/** An account with its changed name and what a provider manages; the same
 * object when nothing changed, as tests change the signed-in person on it. */
function named(u: User): User {
  const displayName = state.names.get(u.id);
  const managed = state.managed.get(u.id);
  if (displayName === undefined && managed === undefined) return u;
  return { ...u, ...(displayName === undefined ? {} : { displayName }), ...managed };
}

/** Lets a provider manage an account's name, and its title if asked, as
 * an adoption over SCIM does. */
export function mockManage(userId: string, managedBy: string, titleManaged = false) {
  state.managed.set(userId, { managedBy, ...(titleManaged ? { titleManaged } : {}) });
}

/** Whether the signed-in person is a guest, whom the mocks show only
 * their channels and the people there. */
export function mockIsGuest(): boolean {
  return state.user.role === 'guest';
}

const guestJoins: ((userId: string) => void)[] = [];

/** Calls `admit` when a guest joins, so chat's mock adds it to its
 * channels as the server does. */
export function mockOnGuestJoin(admit: (userId: string) => void) {
  guestJoins.push(admit);
}

const accountChanges: ((userId: string) => void)[] = [];

/** Lets the chat mock hear an account disabled, erased or enabled again,
 * as the server's chat hears account.disabled and account.enabled. */
export function mockOnAccountChange(tell: (userId: string) => void) {
  accountChanges.push(tell);
}

/** Deletes an account as the server would: it is gone from every list,
 * and deleting one's own signs out. */
export function mockDeleteAccount(userId: string) {
  state.deleted.add(userId);
  mockRealtime.emit('directory', { type: 'profile.updated', userId });
  for (const tell of accountChanges) tell(userId);
  if (userId === state.user.id) state.signedIn = false;
}

/** The deleted accounts, for the directory. */
export function mockRemovedAccounts(): string[] {
  return [...state.deleted];
}

/** Whether the account is the signed-in one and its session was created
 * within ten minutes, as the server asks before one deletes oneself. */
export function mockSignedInRecently(): boolean {
  return state.sessions.some((s) => s.current && Date.now() - Date.parse(s.createdAt) < 600_000);
}

/** Renames an account, as the person or an admin does. */
export function mockRename(userId: string, displayName: string) {
  if (userId === state.user.id) state.user = { ...state.user, displayName };
  else state.names.set(userId, displayName);
}

/** The signed-in person, who owns the personal service accounts. */
export function mockMe(): User {
  return state.user;
}

/** Gives the signed-in person another role than admin (a member, a
 * compliance account); tests call it after signing in. */
export function mockMeAs(role: User['role']) {
  state.user = { ...state.user, role };
}

const colleagues = generatedPeople(bob);

/** Every account with its disabled flag: colleagues, service accounts,
 * assistants and integration accounts too. */
export function mockAllAccounts(): User[] {
  return [
    ...mockAccounts(),
    ...colleagues,
    ...serviceAccounts(),
    ...assistantAccounts(),
    ...integrationAccounts(),
  ]
    .filter((u) => !state.deleted.has(u.id))
    .map((u) =>
      withTerms({
        ...named(u),
        role: state.roles.get(u.id) ?? u.role,
        disabled: u.disabled || state.disabled.has(u.id),
      }),
    );
}

/** A guest's end, changed or not, and none once they are a member. */
function withTerms(u: User): User {
  const { guestUntil, ...rest } = u;
  if (rest.role !== 'guest') return rest;
  const until = state.guestUntil.get(u.id) ?? guestUntil;
  return until === undefined ? rest : { ...rest, guestUntil: until };
}

/** As on the server: another person's assistant is addable only for its
 * owner and admins, another person's service account for its owner only. */
export function mockAddable(u: User): boolean {
  if (u.ownerId === undefined || u.ownerId === state.user.id) return true;
  return u.kind !== 'service' && state.user.role === 'admin';
}

/** As on the server: as addable, and anyone writes to a service account. */
export function mockDirectable(u: User): boolean {
  return mockAddable(u) || u.kind === 'service';
}

/** The enabled accounts the directory lists, or finds for q as the server
 * does (only an admin by the start of an address); undefined for a q too
 * short. */
export function mockDirectory(q: string | null, limit: number): User[] | undefined {
  const enabled = mockAllAccounts().filter((u) => !u.disabled);
  if (q === null) return enabled;
  if (q.trim().length < 2) return undefined;
  return searchPeople(enabled, q, limit, state.user.role === 'admin');
}

/** What an account is, for the chat mock's messages. */
export function mockKind(userId: string): User['kind'] {
  return mockAllAccounts().find((u) => u.id === userId)?.kind ?? 'person';
}

/** Disables or enables an account, as an admin does: the directory hears
 * profile.updated, and the partners of its direct conversations
 * channels.changed (mockOnAccountChange). */
export function mockSetDisabled(userId: string, disabled: boolean) {
  if (disabled) state.disabled.add(userId);
  else state.disabled.delete(userId);
  mockRealtime.emit('directory', { type: 'profile.updated', userId });
  for (const tell of accountChanges) tell(userId);
}

function setDisabled(
  userId: string,
  disabled: boolean,
  response: (status: 200) => { json: (body: User) => Response },
) {
  mockSetDisabled(userId, disabled);
  const user = mockAllAccounts().find((u) => u.id === userId) ?? bob;
  return response(200).json(user);
}

/** Starts the mock signed out with one other device; tests call it. */
export function resetIdentityMock(signedIn = false) {
  resetKeyMock();
  resetSignOnMock();
  resetAssistantMock();
  state.signedIn = signedIn;
  state.user = ada;
  state.disabled = new Set();
  state.roles = new Map();
  state.guestUntil = new Map();
  state.deleted = new Set();
  state.names = new Map();
  state.managed = new Map();
  state.sessions = [
    session('0193a5d0-0000-7000-8000-0000000000a1', firefoxOnLinux, true),
    session('0193a5d0-0000-7000-8000-0000000000a2', safariOnIPhone, false),
  ];
}
resetIdentityMock();
// A sign-on or a connector sign-in that left the page comes back signed in
// (and linked, after a sign-on that linked), and the connector sign-in can
// finish.
const handover = takeHandover(sessionKey) as SessionHandover | undefined;
if (handover) {
  state.signedIn = handover.signedIn;
  if (handover.link) mockLink(handover.link);
}
takeConnectorSignIn();

/** A sign-in or a registration makes the current session new, as the server's would be. */
function renewSession() {
  const at = new Date().toISOString();
  state.sessions = state.sessions.map((s) => (s.current ? { ...s, createdAt: at } : s));
}

function session(id: string, userAgent: string, current: boolean): Session {
  const at = '2026-11-27T09:00:00Z';
  return { id, userAgent, createdAt: at, lastSeenAt: at, current };
}

const base64url = (text: string) =>
  btoa(text).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, '');
const challenge = () => base64url(crypto.randomUUID());
const cookie = (value: string) =>
  `__Host-aiyori_session=${value}; Path=/; Secure; HttpOnly; SameSite=Strict`;
function creationOptions() {
  return {
    challenge: challenge(),
    rp: { id: window.location.hostname, name: 'Aiyori' },
    user: {
      id: base64url(state.user.id),
      name: state.user.email ?? state.user.displayName,
      displayName: state.user.displayName,
    },
    pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
    authenticatorSelection: { residentKey: 'required', userVerification: 'required' },
    timeout: 60000,
  };
}

export const identityHandlers = [
  http.post('/registration/options', async ({ request, response }) => {
    const body = await request.json();
    if (body.token !== 'mock-invite' && body.token !== 'mock-guest-invite')
      return response('default').json(problem(400), { status: 400 });
    if (body.token === 'mock-guest-invite') state.user = gus;
    if (body.displayName) state.user = { ...state.user, displayName: body.displayName };
    return response(200).json({
      ceremonyId: 'mock-registration',
      options: creationOptions(),
      email: state.user.email ?? '',
      existing: false,
    });
  }),
  http.post('/registration', ({ response }) => {
    state.signedIn = true;
    if (mockIsGuest()) for (const admit of guestJoins) admit(state.user.id);
    renewSession();
    return response(201).json(state.user, { headers: { 'Set-Cookie': cookie('mock') } });
  }),
  // With confirm, as the server: only from a session, the person's own
  // passkey; /login then makes the session fresh.
  http.post('/login/options', async ({ request, response }) => {
    // The body is optional: a plain sign-in sends none.
    const text = await new Response(request.body).text();
    const body = text ? (JSON.parse(text) as { confirm?: boolean }) : {};
    if (body.confirm && !state.signedIn)
      return response('default').json(problem(401), { status: 401 });
    return response(200).json({
      ceremonyId: body.confirm ? 'mock-confirm' : 'mock-login',
      options: {
        challenge: challenge(),
        rpId: window.location.hostname,
        userVerification: 'required',
        timeout: 60000,
      },
    });
  }),
  http.post('/login', ({ response }) => {
    state.signedIn = true;
    renewSession();
    // It outlives the next load (a consent page's return), as a cookie does.
    handOver(sessionKey, { signedIn: true } satisfies SessionHandover);
    return response(200).json(state.user, { headers: { 'Set-Cookie': cookie('mock') } });
  }),
  // One click starts a visit as a new account, on a demo instance only.
  http.post('/demo/visits', ({ response }) => {
    if (!mockIsDemo()) return response('default').json(problem(404), { status: 404 });
    state.signedIn = true;
    renewSession();
    return response(200).json(state.user, { headers: { 'Set-Cookie': cookie('mock') } });
  }),
  http.post('/logout', ({ response }) => {
    state.signedIn = false;
    return response(204).empty({ headers: { 'Set-Cookie': cookie('') } });
  }),
  http.get('/me', ({ response }) =>
    state.signedIn
      ? response(200).json(state.user)
      : response('default').json(problem(401), { status: 401 }),
  ),
  http.get('/me/sessions', ({ response }) => response(200).json({ items: state.sessions })),
  http.delete('/me/sessions', ({ response }) => {
    state.signedIn = false;
    return response(204).empty({ headers: { 'Set-Cookie': cookie('') } });
  }),
  http.delete('/me/sessions/{sessionId}', ({ params, response }) => {
    state.sessions = state.sessions.filter((s) => s.id !== params.sessionId);
    mockRealtime.emit(`user:${state.user.id}`, { type: 'session.ended', userId: state.user.id });
    return response(204).empty();
  }),
  // As the server: by name, searched by name or address, of one kind.
  http.get('/users', ({ query, response }) => {
    const q = (query.get('q') ?? '').trim().toLowerCase();
    const kind = query.get('kind');
    const role = query.get('role');
    const found = mockAllAccounts().filter(
      (u) =>
        (kind === null || u.kind === kind) &&
        (role === null || u.role === role) &&
        (u.displayName.toLowerCase().includes(q) || (u.email ?? '').toLowerCase().includes(q)),
    );
    const page = keysetPage(found, (u) => u.displayName, query, { list: 'users' });
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
  http.post('/users/{userId}/disable', ({ params, response }) =>
    setDisabled(params.userId, true, response),
  ),
  http.post('/users/{userId}/enable', ({ params, response }) =>
    setDisabled(params.userId, false, response),
  ),
  http.patch('/users/{userId}/guest', async ({ params, request, response }) => {
    const user = mockAllAccounts().find((u) => u.id === params.userId);
    if (user?.role !== 'guest') return response('default').json(problem(409), { status: 409 });
    state.guestUntil.set(user.id, (await request.json()).guestUntil);
    return response(200).json(withTerms(user));
  }),
  http.put('/users/{userId}/role', async ({ params, request, response }) => {
    const { role } = await request.json();
    state.roles.set(params.userId, role);
    mockRealtime.emit(`user:${params.userId}`, { type: 'role.changed', userId: params.userId });
    const user = mockAllAccounts().find((u) => u.id === params.userId) ?? bob;
    return response(200).json(user);
  }),
];

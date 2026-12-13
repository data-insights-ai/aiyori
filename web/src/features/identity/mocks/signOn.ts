// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { handOver, sessionKey, type SessionHandover } from '../../../mocks/nextLoad';
import { problem } from '../../../mocks/problem';

type Provider = components['schemas']['SignOnProvider'];
type Link = components['schemas']['SignOnLink'];
type Rules = components['schemas']['SignOnRules'];

// Single sign-on as the server keeps it. A sign-on leaves the page for the
// provider, which reloads the mocks; the mock "provider" is the app itself,
// and the session its callback would leave is handed to the next load
// (`nextLoad.ts`), where the identity mock reads it.

function signedInAfter(link?: string) {
  handOver(sessionKey, { signedIn: true, ...(link ? { link } : {}) } satisfies SessionHandover);
}

const created = '2026-11-27T09:00:00Z';
// The addresses an admin registers at the provider, as the api builds them.
const providerUrls = (id: string) => ({
  redirectUrl: `${window.location.origin}/api/v1/sign-on/providers/${id}/callback`,
  backChannelLogoutUrl: `${window.location.origin}/api/v1/sign-on/providers/${id}/logout`,
});

function seedProvider(): Provider {
  const id = '0193a5d0-0000-7000-8000-0000000f0001';
  return {
    id,
    kind: 'oidc',
    name: 'Example SSO',
    issuer: 'https://login.example.org',
    clientId: 'aiyori',
    hasSecret: true,
    signUpDomains: [],
    ...providerUrls(id),
    createdAt: created,
    updatedAt: created,
  };
}

const state = {
  providers: [seedProvider()],
  links: [] as Link[],
  rules: { ssoOnly: false } as Rules,
  // emergency are the emergency accounts' ids (listEmergencyAccounts).
  emergency: [] as string[],
  // demo: the mock runs as a demo instance; off, as every real one does.
  demo: false,
};

/** Makes the mock a demo instance, or not. */
export function mockDemoMode(on: boolean) {
  state.demo = on;
}

/** Turns "SSO only" on or off, as updateSignOnRules does without its checks. */
export function mockSsoOnlyMode(on: boolean) {
  state.rules = { ssoOnly: on };
}

/** Whether the workspace is "SSO only". */
export function mockIsSsoOnly(): boolean {
  return state.rules.ssoOnly;
}

/** Whether the mock starts one-time demo visits. */
export function mockIsDemo(): boolean {
  return state.demo;
}

/** The providers, for the provisioning mock (src/features/scim/mocks). */
export function mockSignOnProviders(): readonly Provider[] {
  return state.providers;
}

/** Starts single sign-on with one provider, no links and the rules off. */
export function resetSignOnMock() {
  state.providers = [seedProvider()];
  state.links = [];
  state.rules = { ssoOnly: false };
  state.emergency = [];
  state.demo = false;
}

/** Links the signed-in person to a provider, as a callback that linked does. */
export function mockLink(providerId: string) {
  const provider = state.providers.find((p) => p.id === providerId);
  if (!provider) return;
  state.links.push({
    id: crypto.randomUUID(),
    issuer: provider.issuer,
    providerId: provider.id,
    providerName: provider.name,
    createdAt: created,
  });
}

const httpsIssuer = (raw: string) => {
  try {
    return new URL(raw).protocol === 'https:';
  } catch {
    return false;
  }
};

const tenantPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

/** A provider's issuer and tenant as the server settles them by kind, or
 * undefined where it answers 422. */
function settle(kind: Provider['kind'], issuer?: string, tenantId?: string) {
  if (kind === 'google') return { issuer: 'https://accounts.google.com' };
  if (kind === 'entra') {
    if (!tenantId || !tenantPattern.test(tenantId)) return undefined;
    return { issuer: `https://login.microsoftonline.com/${tenantId}/v2.0`, tenantId };
  }
  return issuer && httpsIssuer(issuer) ? { issuer } : undefined;
}

const domainsOf = (raw: string[]) =>
  [...new Set(raw.map((d) => d.trim().toLowerCase()))].filter(Boolean).sort();

const noEmergency = 'ssoOnly needs an enabled emergency account with a passkey';
const unfit = problem(422, "the provider's fields do not fit its kind");

type SamlBody = { idpMetadata?: string; idpMetadataUrl?: string; verifiesAddresses?: boolean };
type ClientBody = components['schemas']['SignOnProviderCreate'];

/** An OpenID Connect provider's issuer and client, or undefined for 422. */
function settleClient(body: ClientBody) {
  const settled = settle(body.kind, body.issuer, body.tenantId);
  if (!settled || !body.clientId) return undefined;
  return { ...settled, clientId: body.clientId, hasSecret: Boolean(body.clientSecret) };
}

/** The entity ID of pasted metadata, or the mock identity provider's at a
 * metadata URL. */
const entityIdOf = (body: SamlBody) =>
  /entityID="([^"]+)"/.exec(body.idpMetadata ?? '')?.[1] ??
  (body.idpMetadataUrl ? 'https://idp.example.com/metadata' : undefined);

/** The mock identity provider's side once its metadata is in. */
const identityProviderOf = (entityId?: string) =>
  entityId
    ? {
        enabled: true,
        ssoUrl: 'https://idp.example.com/sso',
        certificatesExpire: ['2027-11-27T09:00:00Z'],
      }
    : { enabled: false, certificatesExpire: [] };

/** A SAML provider as the server takes it: made without its identity
 * provider (not enabled, issuer empty), which its metadata gives later;
 * the entity ID is then the issuer and stays. The service provider's
 * metadata URL is the client; the mock's identity provider always offers
 * one certificate for a year. Undefined where the server answers 422. */
function settleSaml(id: string, body: SamlBody, was?: Provider) {
  const before = was?.saml;
  const kept = before?.enabled ? was?.issuer : undefined;
  const entityId = entityIdOf(body) ?? kept;
  if (kept !== undefined && entityId !== kept) return undefined;
  const metadataUrl = `${window.location.origin}/api/v1/sign-on/providers/${id}/saml/metadata`;
  const idpMetadataUrl = body.idpMetadataUrl ?? before?.idpMetadataUrl;
  return {
    issuer: entityId ?? '',
    clientId: metadataUrl,
    hasSecret: false,
    saml: {
      ...identityProviderOf(entityId),
      ...(idpMetadataUrl ? { idpMetadataUrl } : {}),
      verifiesAddresses: body.verifiesAddresses ?? before?.verifiesAddresses ?? false,
      acsUrl: `${window.location.origin}/api/v1/sign-on/providers/${id}/saml/acs`,
      metadataUrl,
    },
  };
}

export const signOnHandlers = [
  http.get('/sign-on', ({ response }) =>
    response(200).json({
      providers: state.providers
        .filter((p) => p.saml?.enabled !== false)
        .map((p) => ({ id: p.id, name: p.name })),
      ssoOnly: state.rules.ssoOnly,
      ...(state.demo ? { demo: true } : {}),
    }),
  ),
  // A guest's invitation (mock-guest-invite) keeps its passkey under "SSO
  // only"; every other one is then accepted through a provider.
  http.post('/invites/options', async ({ request, response }) => {
    const { token } = await request.json();
    if (token !== 'mock-invite' && token !== 'mock-guest-invite')
      return response('default').json(problem(400, 'the invitation is not valid'), { status: 400 });
    return response(200).json({
      providers: state.providers
        .filter((p) => p.saml?.enabled !== false)
        .map((p) => ({ id: p.id, name: p.name })),
      passkey: !state.rules.ssoOnly || token === 'mock-guest-invite',
    });
  }),
  http.get('/sign-on/providers', ({ response }) => response(200).json({ items: state.providers })),
  http.post('/sign-on/providers', async ({ request, response }) => {
    const body = await request.json();
    const id = crypto.randomUUID();
    const settled = body.kind === 'saml' ? settleSaml(id, body) : settleClient(body);
    if (!settled) return response('default').json(unfit, { status: 422 });
    const provider: Provider = {
      id,
      kind: body.kind,
      name: body.name,
      ...settled,
      signUpDomains: domainsOf(body.signUpDomains ?? []),
      ...providerUrls(id),
      createdAt: created,
      updatedAt: created,
    };
    if (provider.saml) provider.redirectUrl = provider.saml.acsUrl;
    state.providers.push(provider);
    mockRealtime.emit('directory', { type: 'sign_on.changed' });
    return response(201).json(provider);
  }),
  http.patch('/sign-on/providers/{providerId}', async ({ params, request, response }) => {
    const body = await request.json();
    const at = state.providers.findIndex((p) => p.id === params.providerId);
    const was = state.providers[at];
    if (!was) return response('default').json(problem(404), { status: 404 });
    const kind = body.kind ?? was.kind;
    const settled =
      kind === 'saml'
        ? settleSaml(was.id, body, was)
        : settle(kind, body.issuer ?? was.issuer, body.tenantId ?? was.tenantId);
    if (!settled) return response('default').json(unfit, { status: 422 });
    const next: Provider = {
      ...was,
      kind,
      ...settled,
      ...(body.name === undefined ? {} : { name: body.name }),
      ...(body.signUpDomains === undefined ? {} : { signUpDomains: domainsOf(body.signUpDomains) }),
      ...(body.clientId === undefined ? {} : { clientId: body.clientId }),
      ...(body.clientSecret === undefined ? {} : { hasSecret: body.clientSecret !== '' }),
    };
    if (kind !== 'entra') delete next.tenantId;
    if (kind !== 'saml') delete next.saml;
    state.providers[at] = next;
    mockRealtime.emit('directory', { type: 'sign_on.changed' });
    return response(200).json(next);
  }),
  // The mock's person keeps a passkey, so a removal leaves nobody without a way in.
  http.get('/sign-on/providers/{providerId}/removal', ({ params, response }) => {
    const provider = state.providers.find((p) => p.id === params.providerId);
    if (!provider) return response('default').json(problem(404), { status: 404 });
    const links = state.links.filter((l) => l.providerName === provider.name).length;
    return response(200).json({ links, peopleWithoutWayIn: 0 });
  }),
  http.delete('/sign-on/providers/{providerId}', ({ params, response }) => {
    const gone = state.providers.find((p) => p.id === params.providerId);
    state.providers = state.providers.filter((p) => p.id !== params.providerId);
    state.links = state.links.filter((l) => l.providerName !== gone?.name);
    mockRealtime.emit('directory', { type: 'sign_on.changed' });
    return response(204).empty();
  }),
  http.post('/sign-on/providers/{providerId}/start', async ({ request, response }) => {
    const body = await request.json();
    signedInAfter();
    return response(200).json({ url: `${window.location.origin}${body.redirectTo ?? '/'}` });
  }),
  http.get('/sign-on/providers/{providerId}/callback', ({ response }) =>
    response(303).empty({ headers: { Location: '/' } }),
  ),
  // Called by the provider, never by the web app; it ends nothing here.
  http.post('/sign-on/providers/{providerId}/logout', ({ response }) =>
    response(200).empty({ headers: { 'Cache-Control': 'no-store' } }),
  ),
  http.get('/sign-on/rules', ({ response }) => response(200).json(state.rules)),
  http.put('/sign-on/rules', async ({ request, response }) => {
    const body = await request.json();
    if (body.ssoOnly && state.emergency.length === 0)
      return response('default').json(problem(409, noEmergency), { status: 409 });
    state.rules = { ssoOnly: body.ssoOnly };
    return response(200).json(state.rules);
  }),
  // The mock's people keep no passkey the switch would end, so nobody is
  // left without a way in.
  http.get('/sign-on/rules/effect', ({ response }) =>
    response(200).json({ sessions: 0, passkeys: 0, invitations: 0, unlinkedMembers: 0 }),
  ),
  http.get('/sign-on/emergency-accounts', ({ response }) =>
    response(200).json({ items: state.emergency }),
  ),
  // The mock takes any one or two accounts; the server takes enabled
  // admins with a passkey only.
  http.put('/sign-on/emergency-accounts', async ({ request, response }) => {
    const { userIds } = await request.json();
    if (userIds.length > 2 || new Set(userIds).size !== userIds.length)
      return response('default').json(problem(422, 'userIds: at most 2 different admins'), {
        status: 422,
      });
    if (state.rules.ssoOnly && userIds.length === 0)
      return response('default').json(problem(409, noEmergency), { status: 409 });
    state.emergency = userIds;
    return response(200).json({ userIds });
  }),
  http.get('/me/sign-on-links', ({ response }) => response(200).json({ items: state.links })),
  http.post('/me/sign-on-links', async ({ request, response }) => {
    const { providerId } = await request.json();
    signedInAfter(providerId);
    return response(200).json({ url: `${window.location.origin}/settings/devices?signOn=linked` });
  }),
  http.delete('/me/sign-on-links/{linkId}', ({ params, response }) => {
    state.links = state.links.filter((l) => l.id !== params.linkId);
    return response(204).empty();
  }),
];

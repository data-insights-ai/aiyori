// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { serviceAccounts } from '../../identity/mocks/apiKeys';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRuntimeChanged, webhookHosts } from '../../invocations/mocks/agents';
import { deliveryPage } from './webhooks';
import { integrations, logDelivery, secret } from './integrationState';
import { bearerAfter } from './bearer';
import { urlRefusal } from './targets';

type AccountWebhook = components['schemas']['AccountWebhook'];

// Service accounts' webhooks live in integrations.accountWebhooks, one per
// account, as the server keeps them: its owner sets a person's account's,
// an admin the workspace's; an admin or the owner reads and deletes it.
const hooks = () => integrations.accountWebhooks;

const caller = () => mockAccounts()[0];

/** The account, if the caller may read its webhook (change false) or set
 * it (change true); else the status the server answers with. */
function managed(accountId: string, change: boolean): { status: 403 | 404 | 409 } | { ok: true } {
  const account = serviceAccounts().find((a) => a.id === accountId);
  const me = caller();
  if (!account || !me) return { status: 404 };
  const mine = account.ownerId === me.id;
  const admin = me.role === 'admin';
  if (!mine && !admin) return { status: 404 };
  if (!change) return { ok: true };
  if (account.ownerId !== undefined && !mine) return { status: 403 };
  if (account.disabled) return { status: 409 };
  return { ok: true };
}

/** The account's webhook, if the caller may read it (change false) or
 * change it (change true); else the status the server answers with. */
function managedHook(
  accountId: string,
  change: boolean,
): { status: 403 | 404 | 409 } | { hook: AccountWebhook } {
  const may = managed(accountId, change);
  if ('status' in may) return may;
  const hook = hooks().get(accountId);
  return hook ? { hook } : { status: 404 };
}

function changed(accountId: string) {
  const owner = serviceAccounts().find((a) => a.id === accountId)?.ownerId;
  mockRealtime.emit(owner ? `user:${owner}` : 'admins', {
    type: 'account_webhook.changed',
    accountId,
  });
}

/** A delivery of the account's webhook: its log entry and its event, as
 * the server's worker sends them. Tests call it. */
export function mockAccountDelivery(accountId: string) {
  const hook = hooks().get(accountId);
  if (!hook) return;
  logDelivery(integrations.deliveries, hook.id, 'delivered');
  const owner = serviceAccounts().find((a) => a.id === accountId)?.ownerId;
  mockRealtime.emit(owner ? `user:${owner}` : 'admins', {
    type: 'delivery.updated',
    webhookId: hook.id,
    accountId,
  });
}

export const accountWebhookHandlers = [
  http.get('/agents/{agentId}/webhook', ({ params, response }) => {
    const may = managedHook(params.agentId, false);
    if ('status' in may)
      return response('default').json(problem(may.status), { status: may.status });
    return response(200).json(may.hook);
  }),
  http.put('/agents/{agentId}/webhook', async ({ params, request, response }) => {
    const may = managed(params.agentId, true);
    if ('status' in may)
      return response('default').json(problem(may.status), { status: may.status });
    const { url, bearerToken } = await request.json();
    const privileged = caller()?.role === 'admin';
    const refused = urlRefusal(url, privileged);
    if (refused) return response('default').json(problem(422, refused), { status: 422 });
    const existing = hooks().get(params.agentId);
    const bearer = bearerAfter(existing?.bearerTokenSet ?? false, existing?.url, url, bearerToken);
    if (typeof bearer !== 'boolean')
      return response('default').json(problem(422, bearer.refused), { status: 422 });
    if (existing) {
      const hook = { ...existing, url, privileged, bearerTokenSet: bearer };
      hooks().set(params.agentId, hook);
      webhookHosts.set(params.agentId, new URL(url).host);
      changed(params.agentId);
      return response(200).json(hook);
    }
    const hook: AccountWebhook = {
      id: crypto.randomUUID(),
      accountId: params.agentId,
      url,
      privileged,
      bearerTokenSet: bearer,
      createdBy: caller()?.id ?? '',
      createdAt: new Date().toISOString(),
    };
    hooks().set(params.agentId, hook);
    webhookHosts.set(params.agentId, new URL(url).host);
    changed(params.agentId);
    mockRuntimeChanged(params.agentId);
    return response(201).json({ ...hook, secret: secret() });
  }),
  http.delete('/agents/{agentId}/webhook', ({ params, response }) => {
    const may = managed(params.agentId, false);
    if ('status' in may)
      return response('default').json(problem(may.status), { status: may.status });
    if (!hooks().delete(params.agentId))
      return response('default').json(problem(404), { status: 404 });
    webhookHosts.delete(params.agentId);
    changed(params.agentId);
    mockRuntimeChanged(params.agentId);
    return response(204).empty();
  }),
  http.post('/agents/{agentId}/webhook/secret', ({ params, response }) => {
    const may = managedHook(params.agentId, true);
    if ('status' in may)
      return response('default').json(problem(may.status), { status: may.status });
    return response(200).json({ ...may.hook, secret: secret() });
  }),
  http.get('/agents/{agentId}/webhook/deliveries', ({ params, request, response }) => {
    const may = managedHook(params.agentId, false);
    if ('status' in may)
      return response('default').json(problem(may.status), { status: may.status });
    const query = new URL(request.url).searchParams;
    return response(200).json(deliveryPage(integrations.deliveries.get(may.hook.id) ?? [], query));
  }),
];

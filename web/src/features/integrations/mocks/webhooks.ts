// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { addWebhook, hookUrl, integrations, secret } from './integrationState';
import { bearerAfter } from './bearer';
import { urlRefusal } from './targets';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Webhook = components['schemas']['Webhook'];

// The webhooks of a channel, as the server keeps them: only channel owners
// and admins manage them, never in direct or encrypted conversations; an
// incoming webhook posts with its token as its own account.

/** Whether the caller is an admin, whose webhooks are privileged. */
const admin = () => mockAccounts()[0]?.role === 'admin';

/** May the caller manage a channel's integrations? Its owner or an admin. */
export function mayManage(channelId: string): boolean {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && (c.createdBy === me() || mockAccounts()[0]?.role === 'admin');
}

/** May integrations act in the channel? Not in direct or encrypted ones. */
export function integrable(channelId: string): boolean {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && c.kind !== 'direct' && !c.encrypted;
}

function changed(channelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'webhooks.changed', channelId });
}

function issue(hook: Webhook) {
  const value = secret();
  if (hook.kind === 'incoming') {
    return { webhook: hook, secret: value, url: hookUrl(hook.id, value), signingSecret: secret() };
  }
  return { webhook: hook, secret: value };
}

/** One page of a delivery log; the cursor is the offset of the next. */
export function deliveryPage(items: components['schemas']['Delivery'][], query: URLSearchParams) {
  const start = Number(query.get('cursor') ?? '0');
  const end = start + Number(query.get('limit') ?? '50');
  return {
    items: items.slice(start, end),
    ...(end < items.length ? { nextCursor: String(end) } : {}),
  };
}

const find = (webhookId: string) => integrations.webhooks.find((w) => w.id === webhookId);

export const webhookHandlers = [
  http.get('/channels/{channelId}/webhooks', ({ params, response }) => {
    if (!mayManage(params.channelId))
      return response('default').json(problem(403), { status: 403 });
    return response(200).json({
      items: integrations.webhooks.filter((w) => w.channelId === params.channelId),
    });
  }),
  http.post('/channels/{channelId}/webhooks', async ({ params, request, response }) => {
    if (!mayManage(params.channelId))
      return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const outgoing = body.kind === 'outgoing';
    if (!integrable(params.channelId))
      return response('default').json(problem(422), { status: 422 });
    const url = body.url ?? '';
    // An outgoing webhook needs its URL; an incoming one may name an action URL.
    const refused = outgoing || url !== '' ? urlRefusal(url, admin()) : undefined;
    // Trigger words are only for outgoing webhooks, overrides for incoming ones.
    if (outgoing ? body.allowOverrides : body.triggerWords !== undefined)
      return response('default').json(problem(422), { status: 422 });
    if (refused) return response('default').json(problem(422, refused), { status: 422 });
    const bearer = bearerAfter(false, undefined, url === '' ? undefined : url, body.bearerToken);
    if (typeof bearer !== 'boolean')
      return response('default').json(problem(422, bearer.refused), { status: 422 });
    const hook = addWebhook(params.channelId, body.kind, body.name.trim(), {
      allowOverrides: body.allowOverrides ?? false,
      bearerTokenSet: bearer,
      ...(outgoing ? { url, triggerWords: body.triggerWords ?? [] } : url === '' ? {} : { url }),
    });
    changed(hook.channelId);
    return response(201).json(issue(hook));
  }),
  http.patch('/webhooks/{webhookId}', async ({ params, request, response }) => {
    const hook = find(params.webhookId);
    if (!hook) return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    // Trigger words are only for outgoing webhooks, overrides for incoming
    // ones; an empty URL removes an incoming one's action URL.
    if (
      hook.kind === 'incoming' ? body.triggerWords !== undefined : body.allowOverrides !== undefined
    )
      return response('default').json(problem(422), { status: 422 });
    const removes = hook.kind === 'incoming' && body.url === '';
    const refused = body.url === undefined || removes ? undefined : urlRefusal(body.url, admin());
    if (refused) return response('default').json(problem(422, refused), { status: 422 });
    const bearer = changedBearer(
      hook,
      removes ? undefined : (body.url ?? hook.url),
      body.bearerToken,
    );
    if (typeof bearer !== 'boolean')
      return response('default').json(problem(bearer.status, bearer.refused), {
        status: bearer.status,
      });
    hook.bearerTokenSet = bearer;
    // Whoever sets the URL last decides whether the webhook is privileged.
    if (removes) delete hook.url;
    else if (body.url !== undefined) Object.assign(hook, { url: body.url, privileged: admin() });
    if (body.triggerWords !== undefined) hook.triggerWords = body.triggerWords;
    if (body.allowOverrides !== undefined) hook.allowOverrides = body.allowOverrides;
    changed(hook.channelId);
    return response(200).json(hook);
  }),
  http.delete('/webhooks/{webhookId}', ({ params, response }) => {
    const hook = find(params.webhookId);
    if (hook) {
      integrations.webhooks = integrations.webhooks.filter((w) => w.id !== hook.id);
      chat.members.get(hook.channelId)?.delete(hook.accountId);
      changed(hook.channelId);
    }
    return response(204).empty();
  }),
  http.post('/webhooks/{webhookId}/secret', ({ params, response }) => {
    const hook = find(params.webhookId);
    if (!hook) return response('default').json(problem(404), { status: 404 });
    // Only an admin rotates a privileged webhook's secret.
    if (hook.privileged && !admin()) return response('default').json(problem(403), { status: 403 });
    changed(hook.channelId);
    return response(200).json(issue(hook));
  }),
  // Whoever resumes a paused webhook becomes its creator.
  http.post('/webhooks/{webhookId}/resume', ({ params, response }) => {
    const hook = find(params.webhookId);
    if (!hook) return response('default').json(problem(404), { status: 404 });
    if (hook.pausedAt === undefined) return response('default').json(problem(409), { status: 409 });
    delete hook.pausedAt;
    hook.createdBy = me();
    changed(hook.channelId);
    return response(200).json(hook);
  }),
  http.get('/webhooks/{webhookId}/deliveries', ({ params, request, response }) =>
    response(200).json(
      deliveryPage(
        integrations.deliveries.get(params.webhookId) ?? [],
        new URL(request.url).searchParams,
      ),
    ),
  ),
];

/** Whether a changed webhook has a bearer token, or the refusal: only an
 * admin changes the token of a webhook an admin set up, unless an
 * owner's new URL makes it theirs; the rest as bearerAfter says. */
function changedBearer(
  hook: Webhook,
  newUrl: string | undefined,
  token: string | undefined,
): boolean | { status: 403 | 422; refused?: string } {
  if (token !== undefined && hook.privileged && newUrl === hook.url && !admin())
    return { status: 403 };
  const bearer = bearerAfter(hook.bearerTokenSet, hook.url, newUrl, token);
  return typeof bearer === 'boolean' ? bearer : { status: 422, refused: bearer.refused };
}

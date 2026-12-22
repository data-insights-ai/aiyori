// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { mayManage } from '../../integrations/mocks/integrationState';
import { problem } from '../../../mocks/problem';

type Share = components['schemas']['ChannelShare'];

// Shared channels as the server keeps them: admins who read a channel
// invite another workspace or join its invitation (the mock has no other
// workspace: a well-formed code connects to "Partner Org"), owners and
// admins stop sharing.

const shares = new Map<string, Share>();

/** Forgets every share; tests start clean with it. */
export function resetSharesMock() {
  shares.clear();
}

/** Sets what a channel's share did not deliver yet, as the server counts it. */
export function setShareDeliveries(
  channelId: string,
  counts: Pick<Share, 'failedDeliveries' | 'waitingDeliveries'>,
) {
  const share = shares.get(channelId);
  if (!share) return;
  shares.set(channelId, { ...share, ...counts });
  changed(channelId);
}

const admin = () => mockAccounts()[0]?.role === 'admin';

function sharable(channelId: string): boolean {
  const c = chat.channels.find((x) => x.id === channelId);
  return c !== undefined && c.kind !== 'direct' && !c.encrypted && !c.archived;
}

function changed(channelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'share.changed', channelId });
}

function newShare(channelId: string, state: Share['state']): Share {
  const now = new Date();
  return {
    id: crypto.randomUUID(),
    channelId,
    state,
    createdAt: now.toISOString(),
    failedDeliveries: 0,
    waitingDeliveries: 0,
    ...(state === 'invited'
      ? { expiresAt: new Date(now.getTime() + 7 * 24 * 3600_000).toISOString() }
      : {
          peerName: 'Partner Org',
          peerUrl: 'https://chat.partner.example',
          accountId: crypto.randomUUID(),
          connectedAt: now.toISOString(),
        }),
  };
}

export const shareHandlers = [
  http.get('/channels/{channelId}/share', ({ params, response }) => {
    const share = shares.get(params.channelId);
    return response(200).json(share ? { share } : {});
  }),
  http.post('/channels/{channelId}/share', ({ params, response }) => {
    if (!admin()) return response('default').json(problem(403), { status: 403 });
    if (!sharable(params.channelId) || shares.has(params.channelId))
      return response('default').json(problem(409), { status: 409 });
    const share = newShare(params.channelId, 'invited');
    shares.set(params.channelId, share);
    changed(params.channelId);
    return response(201).json({
      share,
      code: `omshare_${crypto.randomUUID().replaceAll('-', '')}`,
      url: window.location.origin,
    });
  }),
  http.post('/channels/{channelId}/share/accept', async ({ params, request, response }) => {
    if (!admin()) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    if (!body.url.startsWith('https://') || !body.code.startsWith('omshare_'))
      return response('default').json(problem(422), {
        status: 422,
      });
    if (!sharable(params.channelId) || shares.has(params.channelId))
      return response('default').json(problem(409), { status: 409 });
    const share = newShare(params.channelId, 'active');
    shares.set(params.channelId, share);
    changed(params.channelId);
    return response(201).json(share);
  }),
  http.delete('/channels/{channelId}/share', ({ params, response }) => {
    if (!mayManage(params.channelId))
      return response('default').json(problem(403), { status: 403 });
    if (!shares.delete(params.channelId))
      return response('default').json(problem(404), { status: 404 });
    changed(params.channelId);
    return response(204).empty();
  }),
  http.get('/channel-shares', ({ response }) => {
    if (!admin()) return response('default').json(problem(403), { status: 403 });
    return response(200).json({ items: [...shares.values()] });
  }),
];

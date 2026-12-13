// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { addMessage, me, state as chat } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { addIntegrationAccount } from '../../integrations/mocks/integrationAccounts';
import { mockRealtime } from '../../../mocks/realtime';
import { integrable, mayManage } from '../../integrations/mocks/webhooks';
import { problem } from '../../../mocks/problem';

type MeetingApp = components['schemas']['MeetingApp'];
type CallSettings = components['schemas']['MeetingCallSettings'];
type MeetingFeed = components['schemas']['MeetingFeed'];
type MeetingImport = components['schemas']['MeetingImport'];

// Meeting transcripts as the server keeps them: Zoom set up by an admin,
// channels connected by their owners through a sign-in, and each import
// posting the transcript as the feed's account. No meeting tool is called.
export const meetings = {
  apps: new Map<MeetingApp['tool'], MeetingApp>(),
  /** Google Meet's Pub/Sub settings; none set at first. */
  google: undefined as Pick<CallSettings, 'pubsubTopic' | 'pushServiceAccount'> | undefined,
  feeds: [] as MeetingFeed[],
  imports: [] as MeetingImport[],
  pending: new Map<string, Omit<MeetingFeed, 'id' | 'accountId' | 'connectedBy' | 'connectedAt'>>(),
  next: 0,
};

export function nextId(): string {
  meetings.next += 1;
  return `0193a5d0-0000-7000-c000-${meetings.next.toString().padStart(12, '0')}`;
}

const isAdmin = () => mockAccounts()[0]?.role === 'admin';
export const origin = () => window.location.origin;

function app(tool: MeetingApp['tool'], clientId: string): MeetingApp {
  return {
    tool,
    clientId,
    redirectUrl: `${origin()}/meetings/callback`,
    eventUrl: `${origin()}/api/v1/meeting-events/${tool}`,
    updatedBy: me(),
    updatedAt: new Date().toISOString(),
  };
}

/** Google Meet's settings as the server answers them. */
function callSettings(): CallSettings {
  return {
    tool: 'google',
    eventUrl: `${origin()}/api/v1/meeting-events/google`,
    ...(meetings.google
      ? { ...meetings.google, updatedBy: me(), updatedAt: new Date().toISOString() }
      : {}),
  };
}

/** Starts over with Zoom set up (Google's client is the connectors mock's),
 * no channel connected, no Pub/Sub topic and no Google account connected. */
export function resetMeetings() {
  Object.assign(meetings, {
    apps: new Map(),
    feeds: [],
    imports: [],
    google: undefined,
    pending: new Map(),
    next: 0,
  });
  meetings.apps.set('zoom', app('zoom', 'mock-zoom-client'));
}

function feedsChanged(channelId: string) {
  mockRealtime.emit(`channel:${channelId}`, { type: 'meeting_feeds.changed', channelId });
}

/** Imports a meeting at once: the transcript's message by the feed's
 * account, with a reply holding its text. */
function importMeeting(feed: MeetingFeed, meetingId: string): MeetingImport {
  const now = new Date().toISOString();
  const root = addMessage(
    feed.channelId,
    feed.accountId,
    `**Meeting ${meetingId}**\n${now.slice(0, 16)} UTC · 30 min`,
  );
  addMessage(feed.channelId, feed.accountId, '[00:00:01] Ada: We ship on Friday.', {
    threadRootId: root.id,
  });
  const imported: MeetingImport = {
    id: nextId(),
    feedId: feed.id,
    meetingId,
    status: 'imported',
    attempts: 1,
    messageId: root.id,
    createdAt: now,
    updatedAt: now,
  };
  meetings.imports.unshift(imported);
  mockRealtime.emit(`channel:${feed.channelId}`, {
    type: 'message.posted',
    channelId: feed.channelId,
    messageId: root.id,
  });
  mockRealtime.emit(`channel:${feed.channelId}`, {
    type: 'meeting_import.updated',
    channelId: feed.channelId,
    feedId: feed.id,
  });
  return imported;
}

/** Whether settings only take from what a feed does, as the server lets
 * someone other than its creator change it: keep or drop the assistant,
 * keep the meeting or limit every meeting to one. */
function narrows(feed: MeetingFeed, to: { assistantId?: string; meetingId?: string }) {
  const assistant = to.assistantId === undefined || to.assistantId === feed.assistantId;
  const meeting =
    to.meetingId === feed.meetingId || (feed.meetingId === undefined && to.meetingId !== undefined);
  return assistant && meeting;
}

const findFeed = (feedId: string) => meetings.feeds.find((f) => f.id === feedId);

const appHandlers = [
  http.get('/meeting-apps', ({ response }) =>
    response(200).json({ items: [...meetings.apps.values()] }),
  ),
  http.put('/meeting-apps/{tool}', async ({ params, request, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const set = app(params.tool, body.clientId.trim());
    meetings.apps.set(params.tool, set);
    mockRealtime.emit('public-channels', { type: 'meeting_apps.changed' });
    return response(200).json(set);
  }),
  http.delete('/meeting-apps/{tool}', ({ params, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    if (new Set(meetings.feeds.map((f) => f.tool)).has(params.tool))
      return response('default').json(problem(409), {
        status: 409,
      });
    meetings.apps.delete(params.tool);
    mockRealtime.emit('public-channels', { type: 'meeting_apps.changed' });
    return response(204).empty();
  }),
  http.get('/meeting-call-settings/{tool}', ({ response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    return response(200).json(callSettings());
  }),
  http.put('/meeting-call-settings/{tool}', async ({ request, response }) => {
    if (!isAdmin()) return response('default').json(problem(403), { status: 403 });
    const { pubsubTopic, pushServiceAccount } = await request.json();
    if (Boolean(pubsubTopic) !== Boolean(pushServiceAccount))
      return response('default').json(problem(422), { status: 422 });
    meetings.google =
      pubsubTopic && pushServiceAccount ? { pubsubTopic, pushServiceAccount } : undefined;
    mockRealtime.emit('public-channels', { type: 'meeting_apps.changed' });
    return response(200).json(callSettings());
  }),
];

/** The issuer each tool names in its answer (RFC 9207). */
const issuers: Record<string, string> = {
  zoom: 'https://zoom.us',
  google: 'https://accounts.google.com',
};

const feedHandlers = [
  http.get('/channels/{channelId}/meeting-feeds', ({ params, response }) => {
    if (!mayManage(params.channelId))
      return response('default').json(problem(403), { status: 403 });
    return response(200).json({
      items: meetings.feeds.filter((f) => f.channelId === params.channelId),
    });
  }),
  http.post('/meeting-feeds/sign-in', async ({ request, response }) => {
    const body = await request.json();
    if (!mayManage(body.channelId)) return response('default').json(problem(403), { status: 403 });
    if (!integrable(body.channelId) || body.tool !== 'zoom' || !meetings.apps.has(body.tool))
      return response('default').json(problem(422), { status: 422 });
    // A state is random and used once, as an authorization server needs it.
    const state = `mock-${crypto.randomUUID()}`;
    meetings.pending.set(state, body);
    const iss = encodeURIComponent(issuers[body.tool] ?? '');
    return response(200).json({
      url: `${origin()}/meetings/callback?state=${state}&code=mock&iss=${iss}`,
    });
  }),
  http.post('/meeting-feeds/sign-in/finish', async ({ request, response }) => {
    const body = await request.json();
    const pending = meetings.pending.get(body.state);
    meetings.pending.delete(body.state);
    // The tool's answer names its issuer, which the page passes on.
    if (!pending || !body.code || body.iss !== issuers[pending.tool])
      return response('default').json(problem(422), { status: 422 });
    const account = addIntegrationAccount('Zoom');
    chat.members.get(pending.channelId)?.add(account.id);
    const feed: MeetingFeed = {
      ...pending,
      id: nextId(),
      accountId: account.id,
      connectedBy: me(),
      connectedAt: new Date().toISOString(),
    };
    meetings.feeds.push(feed);
    feedsChanged(feed.channelId);
    return response(201).json(feed);
  }),
  http.put('/meeting-feeds/{feedId}', async ({ params, request, response }) => {
    const feed = findFeed(params.feedId);
    if (!feed) return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    if (feed.connectedBy !== me() && !narrows(feed, body))
      return response('default').json(problem(403), { status: 403 });
    const { id, tool, channelId, accountId, connectedBy, connectedAt } = feed;
    const updated: MeetingFeed = {
      id,
      tool,
      channelId,
      accountId,
      connectedBy,
      connectedAt,
      ...body,
    };
    meetings.feeds = meetings.feeds.map((f) => (f.id === feed.id ? updated : f));
    feedsChanged(feed.channelId);
    return response(200).json(updated);
  }),
  http.delete('/meeting-feeds/{feedId}', ({ params, response }) => {
    const feed = findFeed(params.feedId);
    if (feed) {
      meetings.feeds = meetings.feeds.filter((f) => f.id !== feed.id);
      meetings.imports = meetings.imports.filter((i) => i.feedId !== feed.id);
      chat.members.get(feed.channelId)?.delete(feed.accountId);
      feedsChanged(feed.channelId);
    }
    return response(204).empty();
  }),
];

const importHandlers = [
  http.get('/meeting-feeds/{feedId}/imports', ({ params, request, response }) => {
    const query = new URL(request.url).searchParams;
    const items = meetings.imports.filter((i) => i.feedId === params.feedId);
    const start = Number(query.get('cursor') ?? '0');
    const end = start + Number(query.get('limit') ?? '50');
    return response(200).json({
      items: items.slice(start, end),
      ...(end < items.length ? { nextCursor: String(end) } : {}),
    });
  }),
  http.post('/meeting-feeds/{feedId}/imports', async ({ params, request, response }) => {
    const feed = findFeed(params.feedId);
    if (!feed) return response('default').json(problem(404), { status: 404 });
    if (feed.connectedBy !== me()) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const earlier = meetings.imports.find(
      (i) => i.feedId === feed.id && i.meetingId === body.meetingId,
    );
    return response(202).json(earlier ?? importMeeting(feed, body.meetingId));
  }),
];

export const meetingHandlers = [...appHandlers, ...feedHandlers, ...importHandlers];

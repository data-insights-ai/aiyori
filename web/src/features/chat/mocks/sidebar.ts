// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, newestIn, state } from './chatState';
import { emitChannelsChanged } from './chat';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { mockOnAccountChange } from '../../identity/mocks/identity';

type Section = components['schemas']['SidebarSection'];

const defaults = (): Section[] =>
  (['favorites', 'channels', 'direct'] as const).map((kind) => ({
    kind,
    collapsed: false,
    sort: 'alphabetical',
    channelIds: [],
  }));

// The person's sidebar as the server keeps it, the same on every device,
// and its version: none before the first change.
let stored: Section[] = defaults();
let version: string | undefined;
let changes = 0;

/** Back to the defaults; the test setup calls it after each test. */
export function resetSidebarMock() {
  stored = defaults();
  version = undefined;
  changes = 0;
}

/** A new version, later than every one before. */
function nextVersion() {
  changes++;
  version = new Date(Date.UTC(2026, 10, 27, 9, 0, 0, changes)).toISOString();
}

const sidebar = () => ({ sections: mine(stored), ...(version ? { updatedAt: version } : {}) });

/** What setMySidebar checks: favorites, channels and direct once each,
 * custom sections named, a conversation placed once. */
function valid(sections: Section[]): boolean {
  const kinds = sections.map((s) => s.kind).filter((k) => k !== 'custom');
  const placed = sections.flatMap((s) => s.channelIds);
  return (
    kinds.length === 3 &&
    new Set(kinds).size === 3 &&
    new Set(placed).size === placed.length &&
    sections.every((s) => (s.kind === 'custom' ? (s.name ?? '').trim() !== '' : !s.name))
  );
}

/** The sections with only the conversations one is in. */
const mine = (sections: Section[]): Section[] =>
  sections.map((s) => ({
    ...s,
    channelIds: s.channelIds.filter((id) => state.members.get(id)?.has(me())),
  }));

export const sidebarHandlers = [
  http.get('/me/sidebar', ({ response }) => response(200).json(sidebar())),
  http.put('/me/sidebar', async ({ request, response }) => {
    const { sections, updatedAt } = await request.json();
    if (!valid(sections)) return response('default').json(problem(422), { status: 422 });
    if (updatedAt !== version) return response(409).json(problem(409));
    stored = mine(
      sections.map((s) =>
        s.kind === 'custom'
          ? { ...s, id: s.id ?? crypto.randomUUID(), name: (s.name ?? '').trim() }
          : s,
      ),
    );
    nextVersion();
    sidebarChanged();
    return response(200).json(sidebar());
  }),
];

function sidebarChanged() {
  mockRealtime.emit(`user:${me()}`, { type: 'sidebar.changed' });
}

/** The person changes their sidebar on another device, for tests of how
 * this one follows; unheard, the event is lost (a reconnect), so this one
 * changes a version that is gone. */
export function mockSidebarFromAnotherDevice(
  change: (sections: Section[]) => Section[],
  { heard = true } = {},
) {
  stored = change(stored);
  nextVersion();
  if (heard) sidebarChanged();
}

/** A server that refuses every change of the sidebar as made on another
 * version, for tests of how the app says so. */
export function conflictingSidebarChanges() {
  return http.put('/me/sidebar', ({ response }) => response(409).json(problem(409)));
}

/** A server that refuses to close a conversation as no direct one (409),
 * for tests of how the sidebar says so. */
export function refusedClosing() {
  return http.put('/channels/{channelId}/hidden', ({ response }) =>
    response('default').json(problem(409), { status: 409 }),
  );
}

/** Closing a direct or group conversation and showing it again, as the
 * server does: the caller's devices hear channels.changed. */
export const hiddenHandlers = [
  http.put('/channels/{channelId}/hidden', ({ params, response }) => {
    const c = state.channels.find((x) => x.id === params.channelId);
    if (!c || !state.members.get(c.id)?.has(me()))
      return response('default').json(problem(404), { status: 404 });
    if (c.kind !== 'direct') return response('default').json(problem(409), { status: 409 });
    state.hidden.set(c.id, newestIn(c.id));
    emitChannelsChanged(c.id);
    return response(204).empty();
  }),
  http.delete('/channels/{channelId}/hidden', ({ params, response }) => {
    if (!state.members.get(params.channelId)?.has(me()))
      return response('default').json(problem(404), { status: 404 });
    if (state.hidden.delete(params.channelId)) emitChannelsChanged(params.channelId);
    return response(204).empty();
  }),
];

// An account disabled, erased or enabled again: the server tells the
// partners of its direct conversations, the caller among them.
mockOnAccountChange((userId) => {
  for (const c of state.channels)
    if (
      c.kind === 'direct' &&
      userId !== me() &&
      c.directMembers?.includes(userId) &&
      c.directMembers.includes(me())
    )
      emitChannelsChanged(c.id);
});

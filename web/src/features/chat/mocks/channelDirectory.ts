// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockIsGuest } from '../../identity/mocks/identity';
import { problem } from '../../../mocks/problem';
import { state, viewChannel } from './chatState';
import { channelHasLabel } from './labels';
import { http } from '../../../mocks/http';

type Channel = components['schemas']['Channel'];
type Sort = 'name' | 'newest' | 'members';

const members = (c: Channel) => state.members.get(c.id)?.size ?? 0;

/** Whether the directory lists `c` for the caller: a public channel or a
 * private one the caller is in, of the type and membership asked for. */
function listed(c: Channel, { type, show }: { type: string; show: string }) {
  const joined = viewChannel(c).role !== undefined;
  if (c.kind === 'direct' || (c.kind === 'private' && !joined)) return false;
  const typed =
    type === 'archived' ? c.archived : !c.archived && (type === 'all' || c.kind === type);
  if (show === 'joined') return typed && joined;
  return show === 'notJoined' ? typed && !joined : typed;
}

/** Compares as the server orders: by name, newest first, most members first. */
function order(sort: Sort) {
  return (a: Channel, b: Channel) => {
    if (sort === 'newest') return b.id.localeCompare(a.id);
    if (sort === 'members' && members(a) !== members(b)) return members(b) - members(a);
    return (a.name ?? '').localeCompare(b.name ?? '');
  };
}

// listChannelDirectory as the server answers it: the public channels and
// the private ones the caller is in, never another private one; of a type,
// joined or not, searched by name or topic, sorted, a page after the
// cursor's channel in that order.
export const directoryHandlers = [
  http.get('/channel-directory', ({ query, response }) => {
    if (mockIsGuest()) return response('default').json(problem(403), { status: 403 });
    const q = (query.get('q') ?? '').trim().toLowerCase();
    const sort: Sort = query.get('sort') ?? 'name';
    const filter = { type: query.get('type') ?? 'all', show: query.get('show') ?? 'all' };
    const label = query.get('label');
    const limit = Number(query.get('limit') ?? 50);
    const cursor = query.get('cursor');
    const compare = order(sort);
    const found = state.channels
      .filter(
        (c) =>
          listed(c, filter) &&
          (!label || channelHasLabel(c.id, label)) &&
          ((c.name ?? '').includes(q) || c.topic.toLowerCase().includes(q)),
      )
      .sort(compare);
    const after = state.channels.find((c) => c.id === cursor);
    const rest = after ? found.filter((c) => compare(c, after) > 0) : found;
    const page = rest.slice(0, limit);
    return response(200).json({
      items: page.map((c) => ({ ...viewChannel(c), memberCount: members(c) })),
      ...(rest.length > limit ? { nextCursor: page.at(-1)?.id ?? '' } : {}),
    });
  }),
];

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockChangesSince, mockSyncSince } from '../../../mocks/realtime';
import { headOf, me, state, viewChannel } from './chatState';
import { followedThreadHeads } from './threads';

// What changed, as the server lists it: in a channel after a position,
// and for the caller since a cursor. The mock's realtime keeps every event
// of a channel's own topic at the position it took and every event of a
// person's own topic. A position the channel never had, and a cursor the
// mock did not give, reset the caller.

export const changeHandlers = [
  http.get('/channels/{channelId}/changes', ({ params, query, response }) => {
    if (!state.channels.some((c) => c.id === params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const since = Number(query.get('since') ?? 0);
    const limit = Number(query.get('limit') ?? 500);
    const { items, seq } = mockChangesSince(params.channelId, since);
    if (since > seq) return response(200).json({ items: [], seq, reset: true });
    return response(200).json({ items: items.slice(0, limit), seq, reset: false });
  }),
  http.get('/sync', ({ query, response }) => {
    const given = /^mock\.(\d+)$/.exec(query.get('cursor') ?? '');
    const reset = !given;
    const { stamp, channels, personal } = mockSyncSince(me(), given ? Number(given[1]) : 0);
    return response(200).json({
      cursor: `mock.${String(stamp)}`,
      reset,
      channels: channels.flatMap(({ channelId }) => {
        const c = state.channels.find((c) => c.id === channelId);
        if (!c || !state.members.get(channelId)?.has(me())) return [];
        return [headOf(channelId, viewChannel(c, true).unread === true)];
      }),
      changes: reset ? [] : personal,
      threads: reset ? [] : followedThreadHeads(channels.map((c) => c.channelId)),
    });
  }),
];

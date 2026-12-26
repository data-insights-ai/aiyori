// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { me, state, viewMessage } from './chatState';
import { ballotsOf, castBallot, closeSealedPoll, sealedPolls } from './sealedPollState';
import { http } from '../../../mocks/http';
import { emitMessageEvent } from './reactions';
import { problem } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';

// Sealed polls of end-to-end encrypted channels in the chat mock, as the
// server answers them: ballots as ciphertext, one per member, and closing.
// The mock reads nothing in a ciphertext and checks no epoch.

/** The sealed poll's message the caller reads, or undefined for a 404. */
export function pollMessage(messageId: string) {
  const m = state.messages.find((x) => x.id === messageId);
  const reads = m !== undefined && state.members.get(m.channelId)?.has(me()) === true;
  return m && reads && !m.deleted && sealedPolls.has(messageId) ? m : undefined;
}

export const sealedPollHandlers = [
  http.get('/messages/{messageId}/ballots', ({ params, query, response }) => {
    if (!pollMessage(params.messageId))
      return response('default').json(problem(404), { status: 404 });
    return response(200).json(
      pageInOrder(ballotsOf(params.messageId) ?? [], (ballot) => ballot.userId, query),
    );
  }),
  http.post('/messages/{messageId}/ballots', async ({ params, request, response }) => {
    const m = pollMessage(params.messageId);
    if (!m) return response('default').json(problem(404), { status: 404 });
    const body = await request.json();
    if (!castBallot(m.id, me(), body.ciphertext, body.replace ?? false))
      return response('default').json(problem(409), { status: 409 });
    emitMessageEvent('interaction.answered', m.id, me());
    return response(200).json(viewMessage(m));
  }),
  http.post('/messages/{messageId}/sealed-poll/close', ({ params, response }) => {
    const m = pollMessage(params.messageId);
    if (!m) return response('default').json(problem(404), { status: 404 });
    const owner = state.channels.find((c) => c.id === m.channelId)?.createdBy === me();
    if (m.authorId !== me() && !owner)
      return response('default').json(problem(403), { status: 403 });
    if (closeSealedPoll(m.id)) emitMessageEvent('poll.closed', m.id, me());
    return response(200).json(viewMessage(m));
  }),
];

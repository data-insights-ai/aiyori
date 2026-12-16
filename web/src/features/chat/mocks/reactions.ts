// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { acknowledge, addReaction, removeReaction, unacknowledge } from './chatExtraState';
import { deactivated, me, state } from './chatState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { postingRefusal } from './channelSettings';
import { reactedToMine } from '../../notify/mocks/notifyState';

// Reactions and acknowledgements in the chat mock, as the server answers
// them; the events go out as the server's would.

const findMessage = (id: string) => state.messages.find((m) => m.id === id);

/** A message event for everyone in its channel, ids only, as the
 * server's outbox sends it (reactions and form answers). */
export function emitMessageEvent(type: string, messageId: string, userId: string) {
  const m = findMessage(messageId);
  if (!m) return;
  mockRealtime.emit(
    `channel:${m.channelId}`,
    {
      type,
      channelId: m.channelId,
      messageId,
      userId,
      ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
    },
    { alsoInChannel: m.alsoInChannel === true },
  );
}

/** Someone else reacts: the reaction and its realtime event, and to the
 * caller's own message notify's entry about it. */
export function mockReactionFromBob(messageId: string, emoji: string) {
  const bob = mockAccounts()[1];
  if (!bob || !addReaction(messageId, emoji, bob.id)) return;
  emitMessageEvent('reaction.added', messageId, bob.id);
  const m = findMessage(messageId);
  if (m?.authorId !== me()) return;
  const thread = m.threadRootId ? { threadRootId: m.threadRootId } : {};
  reactedToMine({ channelId: m.channelId, messageId, ...thread }, bob.id);
}

export const reactionHandlers = [
  http.put('/messages/{messageId}/reactions/{emoji}', ({ params, response }) => {
    const m = findMessage(params.messageId);
    // As the server: a read-only direct conversation takes no reaction.
    const c = m && state.channels.find((x) => x.id === m.channelId);
    if (!m || m.deleted || (c && deactivated(c)))
      return response('default').json(problem(409), { status: 409 });
    if (c && postingRefusal(c, 'react'))
      return response('default').json(problem(403), { status: 403 });
    if (addReaction(m.id, params.emoji, me())) emitMessageEvent('reaction.added', m.id, me());
    return response(204).empty();
  }),
  http.delete('/messages/{messageId}/reactions/{emoji}', ({ params, response }) => {
    if (removeReaction(params.messageId, params.emoji, me()))
      emitMessageEvent('reaction.removed', params.messageId, me());
    return response(204).empty();
  }),
  http.put('/messages/{messageId}/acknowledgement', ({ params, response }) => {
    const m = findMessage(params.messageId);
    if (!m) return response('default').json(problem(404), { status: 404 });
    if (!state.members.get(m.channelId)?.has(me()))
      return response('default').json(problem(403), { status: 403 });
    if (m.deleted || !m.priority?.requestAck)
      return response('default').json(problem(409), { status: 409 });
    if (acknowledge(m.id, me())) emitMessageEvent('message.acknowledged', m.id, me());
    return response(204).empty();
  }),
  http.delete('/messages/{messageId}/acknowledgement', ({ params, response }) => {
    if (unacknowledge(params.messageId, me()))
      emitMessageEvent('message.unacknowledged', params.messageId, me());
    return response(204).empty();
  }),
];

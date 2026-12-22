// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { extraState, followThread } from './chatExtraState';
import { isNews, me, stamp, state, threadSeqOf, viewMessage } from './chatState';
import { http } from '../../../mocks/http';
import { seen } from '../../notify/mocks/notifyState';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';

// Followed threads in the chat mock, as the server answers them: the
// list with its unread filter, reading a thread, and following or
// unfollowing one by choice, which an unfollow holds against others'
// replies (chatState.ts follow).

const findMessage = (id: string) => state.messages.find((m) => m.id === id);

/** A followed thread as listMyThreads sums it up; none when it is not
 * listed (no reply, unfollowed, not readable, or read with unreadOnly). */
function followedThread(rootId: string, read: string, unreadOnly: boolean) {
  const root = findMessage(rootId);
  const replies = state.messages.filter((m) => m.threadRootId === rootId);
  const last = replies.at(-1);
  if (extraState.unfollowed.has(rootId) || !root || !last) return [];
  if (!state.members.get(root.channelId)?.has(me())) return [];
  const readAt = extraState.threadReadAt.get(rootId);
  const unread = replies.filter(
    (r) => isNews(r, read, readAt) && r.authorId !== me() && !r.deleted,
  );
  if (unreadOnly && unread.length === 0) return [];
  return [
    {
      root: viewMessage(root),
      lastReplyId: last.id,
      unreadCount: Math.min(unread.length, 100),
      seq: threadSeqOf(root.channelId, rootId),
    },
  ];
}

/** The followed threads with unread replies, newest reply first, as the
 * inbox gathers them. */
export function unreadFollowedThreads() {
  return [...extraState.threadReads]
    .flatMap(([rootId, read]) => followedThread(rootId, read, true))
    .sort((a, b) => b.lastReplyId.localeCompare(a.lastReplyId));
}

/** The positions of the followed threads, as syncChanges lists them: in
 * the conversations given, those with news. */
export function followedThreadHeads(channelIds: string[]) {
  return [...extraState.threadReads.keys()].flatMap((rootId) => {
    const root = findMessage(rootId);
    if (!root || extraState.unfollowed.has(rootId) || !channelIds.includes(root.channelId))
      return [];
    if (!state.members.get(root.channelId)?.has(me())) return [];
    const seq = threadSeqOf(root.channelId, rootId);
    return seq > 0 ? [{ channelId: root.channelId, threadRootId: rootId, seq }] : [];
  });
}

/** The caller's other devices hear that they followed or unfollowed a thread. */
function emitFollowing(type: string, root: { id: string; channelId: string }) {
  mockRealtime.emit(`user:${me()}`, { type, channelId: root.channelId, threadRootId: root.id });
}

/** The thread's first message, or the problem the server answers. */
function rootOf(messageId: string) {
  const m = findMessage(messageId);
  if (!m) return { status: 404 } as const;
  if (m.threadRootId !== undefined) return { status: 400 } as const;
  return { root: m };
}

export const threadHandlers = [
  http.get('/threads', ({ query, response }) => {
    const roots = query.getAll('root');
    if (roots.length > 0)
      return response(200).json({
        items: roots.flatMap((rootId) => {
          const read = extraState.threadReads.get(rootId);
          return read === undefined ? [] : followedThread(rootId, read, false);
        }),
      });
    const unreadOnly = query.get('unread') === 'true';
    const items = unreadOnly
      ? unreadFollowedThreads()
      : [...extraState.threadReads]
          .flatMap(([rootId, read]) => followedThread(rootId, read, false))
          .sort((a, b) => b.lastReplyId.localeCompare(a.lastReplyId));
    return response(200).json(pageInOrder(items, (thread) => thread.root.id, query));
  }),
  // Every followed thread with unread replies is read to its newest one.
  http.post('/threads/read', ({ response }) => {
    for (const [rootId, read] of extraState.threadReads)
      for (const thread of followedThread(rootId, read, true)) {
        followThread(rootId, thread.lastReplyId);
        extraState.threadReadAt.set(rootId, stamp());
        mockRealtime.emit(`user:${me()}`, { type: 'thread.read', threadRootId: rootId });
        seen('', thread.lastReplyId, rootId);
      }
    return response(204).empty();
  }),
  http.post('/messages/{messageId}/read', async ({ params, request, response }) => {
    const body = await request.json();
    const read = extraState.threadReads.get(params.messageId);
    if (read !== undefined && body.messageId >= read) {
      followThread(params.messageId, body.messageId);
      extraState.threadReadAt.set(params.messageId, stamp());
      mockRealtime.emit(`user:${me()}`, { type: 'thread.read', threadRootId: params.messageId });
    } else if (
      read === undefined &&
      body.messageId > (extraState.onlyRead.get(params.messageId) ?? '')
    ) {
      extraState.onlyRead.set(params.messageId, body.messageId);
    }
    seen('', body.messageId, params.messageId);
    return response(204).empty();
  }),
  http.put('/messages/{messageId}/follow', ({ params, response }) => {
    const found = rootOf(params.messageId);
    if (!found.root) return response('default').json(problem(found.status), found);
    const { root } = found;
    if (root.deleted) return response('default').json(problem(409), { status: 409 });
    const followed = extraState.threadReads.has(root.id);
    if (followed && !extraState.unfollowed.has(root.id)) return response(204).empty();
    // A thread never followed nor read starts read up to its newest reply.
    const known = followed || extraState.onlyRead.has(root.id);
    const last = state.messages.filter((r) => r.threadRootId === root.id).at(-1);
    followThread(root.id, known ? '' : (last?.id ?? ''));
    emitFollowing('thread.followed', root);
    return response(204).empty();
  }),
  http.delete('/messages/{messageId}/follow', ({ params, response }) => {
    const found = rootOf(params.messageId);
    if (!found.root) return response('default').json(problem(found.status), found);
    if (!extraState.unfollowed.has(found.root.id)) {
      extraState.unfollowed.add(found.root.id);
      emitFollowing('thread.unfollowed', found.root);
    }
    return response(204).empty();
  }),
];

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { alertMe, notifyMe } from '../../notify/mocks/notifyState';
import { addMessage, me, state } from './chatState';

// Bob, the mock's other person, writes while the caller watches: what the
// tests and the dev console (window.mockMessageFromBob) use to see a
// message arrive live.

type MessagePriority = components['schemas']['MessagePriority'];

/** Someone else writes in a channel, or replies in a thread: the message
 * and its realtime event, as the server would send them, and what notify
 * stores for the caller. */
export function mockMessageFromBob(
  channelId: string,
  markdown: string,
  { threadRootId, priority }: { threadRootId?: string; priority?: MessagePriority } = {},
) {
  const bob = mockAccounts()[1];
  if (!bob) return;
  const m = addMessage(channelId, bob.id, markdown, {
    ...(threadRootId ? { threadRootId } : {}),
    ...(priority ? { priority } : {}),
  });
  mockRealtime.emit(`channel:${channelId}`, {
    type: 'message.posted',
    channelId,
    messageId: m.id,
    userId: bob.id,
    ...(threadRootId ? { threadRootId } : {}),
  });
  // The caller is an admin, who reads the statistics a message changes.
  mockRealtime.emit(`user:${me()}`, { type: 'statistics.changed' });
  tellMe(channelId, bob.id, m.id, threadRootId);
}

/** What notify would do for the caller about Bob's message: store a
 * mention of them (with chat's event to their topic), with the message's
 * priority when it has one, or alert them of a direct message or a reply
 * in a thread they are in. A mention of everyone stores nothing. */
function tellMe(channelId: string, actorId: string, messageId: string, threadRootId?: string) {
  const channel = state.channels.find((c) => c.id === channelId);
  const message = state.messages.find((m) => m.id === messageId);
  const text = message?.markdown ?? '';
  const level = message?.priority?.level;
  const priority = level && level !== 'standard' ? { priority: level } : {};
  if (text.includes(`<@${me()}>`) && state.members.get(channelId)?.has(me())) {
    const where = { channelId, messageId, ...(threadRootId ? { threadRootId } : {}), ...priority };
    mockRealtime.emit(`user:${me()}`, { type: 'mention.added', ...where });
    notifyMe('mention', { ...where, actorId });
    return;
  }
  const inThread =
    threadRootId !== undefined &&
    state.messages.some(
      (m) => (m.id === threadRootId || m.threadRootId === threadRootId) && m.authorId === me(),
    );
  if (inThread) alertMe({ channelId, messageId, threadRootId });
  else if (channel?.kind === 'direct') alertMe({ channelId, messageId });
}

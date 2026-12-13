// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

// The chat mock's memory of reactions, acknowledgements and followed
// threads, beside chatState.ts; reactions.ts and threads.ts answer from it.

type Acknowledgement = components['schemas']['Acknowledgement'];
type Priority = components['schemas']['MessagePriority'];

interface Reacted {
  emoji: string;
  userId: string;
}

export const extraState = {
  /** Per message, oldest first. */
  reactions: new Map<string, Reacted[]>(),
  /** The threads the caller follows and their read position, '' for none. */
  threadReads: new Map<string, string>(),
  /** Where the caller read threads they do not follow, which following
   * starts from. */
  onlyRead: new Map<string, string>(),
  /** When the caller last marked each thread read. */
  threadReadAt: new Map<string, string>(),
  /** The threads the caller unfollowed; their read position stays. */
  unfollowed: new Set<string>(),
  /** Who acknowledged each message, the first first. */
  acks: new Map<string, Acknowledgement[]>(),
};

export function resetExtraState() {
  extraState.reactions = new Map();
  extraState.threadReads = new Map();
  extraState.onlyRead = new Map();
  extraState.threadReadAt = new Map();
  extraState.unfollowed = new Set();
  extraState.acks = new Map();
}

/** A message's reactions as the server sums them up for `me`. */
export function reactionsOf(messageId: string, me: string) {
  const out: { emoji: string; count: number; userIds: string[]; reacted: boolean }[] = [];
  for (const r of extraState.reactions.get(messageId) ?? []) {
    let entry = out.find((e) => e.emoji === r.emoji);
    if (!entry) {
      entry = { emoji: r.emoji, count: 0, userIds: [], reacted: false };
      out.push(entry);
    }
    entry.count += 1;
    entry.userIds.push(r.userId);
    entry.reacted ||= r.userId === me;
  }
  return out;
}

/** Adds a reaction; false when it was there already. */
export function addReaction(messageId: string, emoji: string, userId: string): boolean {
  const list = extraState.reactions.get(messageId) ?? [];
  if (list.some((r) => r.emoji === emoji && r.userId === userId)) return false;
  extraState.reactions.set(messageId, [...list, { emoji, userId }]);
  return true;
}

/** Takes a reaction back; false when there was none. */
export function removeReaction(messageId: string, emoji: string, userId: string): boolean {
  const list = extraState.reactions.get(messageId) ?? [];
  const rest = list.filter((r) => r.emoji !== emoji || r.userId !== userId);
  extraState.reactions.set(messageId, rest);
  return rest.length < list.length;
}

/** The caller follows a thread, read up to `readId` when it is newer;
 * one they unfollowed only with `refollow` (their reply, a mention). */
export function followThread(rootId: string, readId = '', refollow = true) {
  if (refollow) extraState.unfollowed.delete(rootId);
  const read = extraState.threadReads.get(rootId) ?? extraState.onlyRead.get(rootId) ?? '';
  extraState.onlyRead.delete(rootId);
  extraState.threadReads.set(rootId, readId > read ? readId : read);
}

/** Whether the caller follows the thread of a first message, as the
 * server says it: as they chose, or else as its author. */
export function following(rootId: string, authorId: string, me: string): boolean {
  if (extraState.unfollowed.has(rootId)) return false;
  return extraState.threadReads.has(rootId) || authorId === me;
}

/** A new message's priority as the server keeps it: none for a standard
 * one that asks for no acknowledgement. */
export function postedPriority(p: Priority | undefined): Priority | undefined {
  if (!p || (p.level === 'standard' && !p.requestAck)) return undefined;
  return { level: p.level, requestAck: p.requestAck };
}

/** Who acknowledged a message, the first first. */
export function acknowledgementsOf(messageId: string): Acknowledgement[] {
  return [...(extraState.acks.get(messageId) ?? [])];
}

/** Records an acknowledgement; false when there was one already. */
export function acknowledge(
  messageId: string,
  userId: string,
  at = new Date().toISOString(),
): boolean {
  const list = extraState.acks.get(messageId) ?? [];
  if (list.some((a) => a.userId === userId)) return false;
  extraState.acks.set(messageId, [...list, { userId, acknowledgedAt: at }]);
  return true;
}

/** Takes an acknowledgement back; false when there was none. */
export function unacknowledge(messageId: string, userId: string): boolean {
  const list = extraState.acks.get(messageId) ?? [];
  const rest = list.filter((a) => a.userId !== userId);
  extraState.acks.set(messageId, rest);
  return rest.length < list.length;
}

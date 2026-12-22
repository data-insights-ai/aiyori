// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

// The chat mock's memory of sealed polls (docs/explanation/documents-and-polls.md, "Polls, sealed"),
// beside chatState.ts; sealedPolls.ts answers from it. As on the server, it
// keeps only the modes, closesAt and each voter's ballot as ciphertext:
// the question, options and choices are in the ciphertext, which the
// encryption feature's devices open and tally.

type SealedPoll = components['schemas']['SealedPoll'];
type NewSealedPoll = components['schemas']['NewSealedPoll'];
type SealedBallot = components['schemas']['SealedBallot'];

interface Kept {
  votes: SealedPoll['votes'];
  ballot: SealedPoll['ballot'];
  closesAt?: string;
  closedAt?: string;
  /** One per voter, the latest. */
  ballots: SealedBallot[];
}

export const sealedPolls = new Map<string, Kept>();

export function resetSealedPolls() {
  sealedPolls.clear();
}

/** The status the server refuses a new sealed poll with, or undefined:
 * only with ciphertext, never anonymous, closing in the future. */
export function sealedPollRefusal(body: {
  ciphertext?: string;
  sealedPoll?: NewSealedPoll;
}): 422 | undefined {
  const p = body.sealedPoll;
  if (p === undefined) return undefined;
  if (body.ciphertext === undefined || p.ballot === 'anonymous') return 422;
  return p.closesAt !== undefined && Date.parse(p.closesAt) <= Date.now() ? 422 : undefined;
}

export function addSealedPoll(messageId: string, p: NewSealedPoll) {
  sealedPolls.set(messageId, {
    votes: p.votes ?? 'changeable',
    ballot: 'open',
    ...(p.closesAt === undefined ? {} : { closesAt: p.closesAt }),
    ballots: [],
  });
}

const closed = (p: Kept) =>
  p.closedAt !== undefined || (p.closesAt !== undefined && Date.parse(p.closesAt) <= Date.now());

/** A sealed poll as the server shows it to `me`, who may vote when
 * `member`. */
export function sealedPollView(
  messageId: string,
  me: string,
  member: boolean,
): SealedPoll | undefined {
  const p = sealedPolls.get(messageId);
  if (!p) return undefined;
  const voted = p.ballots.some((b) => b.userId === me);
  const open = member && !closed(p);
  return {
    votes: p.votes,
    ballot: p.ballot,
    ...(p.closesAt === undefined ? {} : { closesAt: p.closesAt }),
    ...(p.closedAt === undefined ? {} : { closedAt: p.closedAt }),
    voters: p.ballots.length,
    voted,
    canVote: open && !voted,
    canChange: open && voted && p.votes === 'changeable',
  };
}

/** Stores userId's ballot as the server does; false when the poll takes
 * none from them (closed, a second one without replace, replace on a
 * final poll). */
export function castBallot(
  messageId: string,
  userId: string,
  ciphertext: string,
  replace: boolean,
): boolean {
  const p = sealedPolls.get(messageId);
  if (!p || closed(p) || (replace && p.votes !== 'changeable')) return false;
  const earlier = p.ballots.findIndex((b) => b.userId === userId);
  if (earlier >= 0 && !replace) return false;
  if (earlier >= 0) p.ballots.splice(earlier, 1);
  p.ballots.push({ userId, ciphertext, castAt: new Date().toISOString() });
  return true;
}

/** Closes the poll once; false when it was closed by hand already. */
export function closeSealedPoll(messageId: string): boolean {
  const p = sealedPolls.get(messageId);
  if (!p || p.closedAt !== undefined) return false;
  p.closedAt = new Date().toISOString();
  return true;
}

/** The poll's ballots by voter, as listSealedBallots answers. */
export const ballotsOf = (messageId: string): SealedBallot[] | undefined =>
  sealedPolls.get(messageId)?.ballots.toSorted((a, b) => a.userId.localeCompare(b.userId));

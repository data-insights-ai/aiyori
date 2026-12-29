// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../../api/schema.gen';
import { BallotBox, type SigningKey } from './ballotBox';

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
  /** An anonymous poll's requests and ballots, and what closes it. */
  box?: BallotBox;
  digest?: string;
  closing?: ReturnType<typeof setTimeout>;
}

export const sealedPolls = new Map<string, Kept>();

/** The keys made for polls not posted yet. */
export const ballotKeys = new Map<string, SigningKey>();

export function resetSealedPolls() {
  for (const p of sealedPolls.values()) clearTimeout(p.closing);
  sealedPolls.clear();
  ballotKeys.clear();
}

/** The status the server refuses a new sealed poll with, or undefined:
 * only with ciphertext, closing in the future, and an anonymous one with a
 * key of its own, its digest and at least a quarter of an hour. */
export function sealedPollRefusal(body: {
  ciphertext?: string;
  sealedPoll?: NewSealedPoll;
}): 422 | undefined {
  const p = body.sealedPoll;
  if (p === undefined) return undefined;
  if (body.ciphertext === undefined) return 422;
  const left = p.closesAt === undefined ? undefined : Date.parse(p.closesAt) - Date.now();
  if (p.ballot !== 'anonymous') return left !== undefined && left <= 0 ? 422 : undefined;
  const sound = p.keyId !== undefined && ballotKeys.has(p.keyId) && p.digest !== undefined;
  return sound && left !== undefined && left >= 14 * 60_000 ? undefined : 422;
}

/** Keeps a new sealed poll; an anonymous one closes by itself, which
 * closed tells. */
export function addSealedPoll(messageId: string, p: NewSealedPoll, closed: () => void) {
  const key = ballotKeys.get(p.keyId ?? '');
  const kept: Kept = {
    votes: p.votes ?? 'changeable',
    ballot: p.ballot ?? 'open',
    ...(p.closesAt === undefined ? {} : { closesAt: p.closesAt }),
    ballots: [],
  };
  if (key && p.digest !== undefined && p.closesAt !== undefined) {
    kept.digest = p.digest;
    kept.box = new BallotBox(key);
    ballotKeys.delete(key.id);
    kept.closing = setTimeout(
      () => {
        if (closeSealedPoll(messageId)) closed();
      },
      Date.parse(p.closesAt) - Date.now(),
    );
  }
  sealedPolls.set(messageId, kept);
}

/** Whether a poll still takes tokens and ballots. */
export const takesVotes = (p: Kept) => !closed(p);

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
  const voted = (p.box?.requests ?? p.ballots).some((b) => b.userId === me);
  const boxed = p.closedAt === undefined ? 0 : p.box?.ballots.length;
  const open = member && !closed(p);
  return {
    votes: p.votes,
    ballot: p.ballot,
    ...(p.closesAt === undefined ? {} : { closesAt: p.closesAt }),
    ...(p.closedAt === undefined ? {} : { closedAt: p.closedAt }),
    voters: p.box ? (boxed ?? 0) : p.ballots.length,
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

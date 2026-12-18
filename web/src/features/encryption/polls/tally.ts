// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { OpenedBallot } from '../crypto';

/** A ballot as the server lists it, with what this device opened of it. */
export interface Listed {
  userId: string;
  /** As the server lists it (base64). */
  ciphertext: string;
  opened: OpenedBallot;
}

/** A sealed poll as its message sealed it: its id is the message's. */
export interface SealedPollShape {
  id: string;
  /** How many options; their values are their positions from "1". */
  options: number;
  multiple: boolean;
}

/** What this device counts of a sealed poll's ballots. */
export interface Tally {
  /** Votes by option value. */
  votes: Map<string, number>;
  /** Who chose what, of the ballots counted. */
  counted: { userId: string; choice: string[] }[];
  /** Ballots this device cannot open (sealed before it joined the
   * group, or in an epoch it never held): counted apart, never guessed. */
  unopened: number;
  /** Ballots this device opened and dropped (dropOf). */
  dropped: number;
}

/** Why a ballot this device opened does not count, or undefined when it
 * does. The server checks only the epoch a ballot claims, so a member
 * could hand in another's ciphertext, or one of another poll, as theirs:
 * a ballot counts only from the voter the server lists it under, by the
 * MLS credential of the device that sealed it (trusted then), for this
 * poll, and with a choice the poll offers. A ciphertext the server
 * listed as a message is no ballot. */
export function dropOf(poll: SealedPollShape, row: Listed): string | undefined {
  const o = row.opened;
  if (o.state === 'notBallot') return 'no ballot';
  if (o.state !== 'open') return undefined;
  if (o.sender.userId !== row.userId || !o.sender.verified) return 'not its voter';
  if (o.ballot.pollId !== poll.id) return 'another poll';
  const { choice } = o.ballot;
  const valid =
    choice.length > 0 &&
    new Set(choice).size === choice.length &&
    (poll.multiple || choice.length === 1) &&
    choice.every((c) => /^[1-9]\d*$/.test(c) && Number(c) <= poll.options);
  return valid ? undefined : 'no valid choice';
}

/**
 * Tallies a sealed poll's listed ballots on this device (ADR 0038, "Polls,
 * sealed"). A ballot that cannot be opened counts apart; one dropOf
 * refuses is dropped; one whose ciphertext a counted ballot has already
 * is dropped as a repeat; of two of one voter, which the server lists
 * only once, the one sealed later counts.
 */
export function tally(poll: SealedPollShape, rows: readonly Listed[]): Tally {
  let unopened = 0;
  let dropped = 0;
  const byVoter = new Map<string, { choice: string[]; at: number; ciphertext: string }>();
  const seen = new Set<string>();
  for (const row of rows) {
    const o = row.opened;
    if (o.state === 'unopened') {
      unopened++;
      continue;
    }
    if (o.state !== 'open' || dropOf(poll, row) !== undefined || seen.has(row.ciphertext)) {
      dropped++;
      continue;
    }
    const earlier = byVoter.get(row.userId);
    if (earlier) dropped++;
    if (earlier && earlier.at >= o.ballot.at) continue;
    seen.add(row.ciphertext);
    byVoter.set(row.userId, {
      choice: o.ballot.choice,
      at: o.ballot.at,
      ciphertext: row.ciphertext,
    });
  }
  const votes = new Map<string, number>();
  const counted = [...byVoter].map(([userId, b]) => {
    for (const c of b.choice) votes.set(c, (votes.get(c) ?? 0) + 1);
    return { userId, choice: b.choice };
  });
  return { votes, counted, unopened, dropped };
}

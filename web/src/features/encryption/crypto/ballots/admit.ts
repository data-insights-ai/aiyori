// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Every check a listed ballot passes before a device counts it, in one
// place and in the order docs/explanation/documents-and-polls.md, "Polls, sealed", lists them: a ballot
// this device opened just now and one it kept or restored from the backup
// go through the same function, so the two cannot drift.
import type { Sender } from '../payload';
import type { Known } from '../trust';
import type { Envelope } from './seal';

/** What admit reads of a ballot's plaintext (ballots.ts, Ballot). */
interface Choice {
  pollId: string;
  choice: string[];
  at: number;
}

/** A sealed poll as its message is listed: its id, the generation and
 * epoch it was sealed in, and its options' count and choice mode. */
export interface PollPlace {
  id: string;
  g: number;
  e: number;
  options: number;
  multiple: boolean;
}

/** What the device made of a ballot's bytes: the ballot with the sender
 * its leaf names (verified: trusted in its epoch and in the group by a
 * member's add then), bytes that are none, or bytes it cannot open. */
export type Found = { sender: Sender; ballot: Choice } | 'notBallot' | 'unopened';

/** A listed ballot as the device counts it: the voter's choice, dropped
 * (with the check it failed), or one it cannot open, counted apart. */
export type Admitted =
  | { state: 'counted'; choice: string[]; at: number }
  | { state: 'dropped'; why: string }
  | { state: 'unopened' };

const dropped = (why: string): Admitted => ({ state: 'dropped', why });

/** Whether a choice is one the poll offers. */
export const validChoice = (
  poll: Pick<PollPlace, 'options' | 'multiple'>,
  choice: readonly string[],
) =>
  choice.length > 0 &&
  new Set(choice).size === choice.length &&
  (poll.multiple || choice.length === 1) &&
  choice.every((c) => /^[1-9]\d*$/.test(c) && Number(c) <= poll.options);

/**
 * Whether a device counts a ballot listed under rowUserId. trustNow is the
 * group's trust from a sync just now; without one nothing counts, kept or
 * not: a cached verdict never stands in for today's trust.
 */
export function admit(c: {
  rowUserId: string;
  env: Envelope | undefined;
  poll: PollPlace | undefined;
  trustNow: Known | undefined;
  found: Found;
}): Admitted {
  const { env, poll, found } = c;
  // 1. A ballot's envelope.
  if (!env) return dropped('no ballot');
  // 2. A poll message whose epoch is known, and today's trust, from a
  // sync just now; without either, the device counts nothing.
  if (!poll || !c.trustNow) return { state: 'unopened' };
  // 3. Sealed in the poll's epoch or later: a member removed since may
  // still hold an earlier epoch's secret.
  if (env.g < poll.g || (env.g === poll.g && env.e < poll.e)) return dropped('before its poll');
  // 4. Opened with its epoch's secret, signed by the leaf it names, of
  // a ballot's kind.
  if (found === 'unopened') return { state: 'unopened' };
  if (found === 'notBallot') return dropped('no ballot');
  const { sender, ballot } = found;
  // 5. From the voter the server lists it under.
  if (sender.userId !== c.rowUserId) return dropped('not its voter');
  // 6. Its device trusted in its epoch, and in the group then.
  if (!sender.verified) return dropped('not trusted then');
  // 7. Its device trusted now: a removed member's or revoked device's
  // ballot counts no more.
  if (c.trustNow.get(sender.deviceId)?.userId !== sender.userId) return dropped('not trusted now');
  // 8. For this poll.
  if (ballot.pollId !== poll.id) return dropped('another poll');
  // 9. A choice the poll offers.
  if (!validChoice(poll, ballot.choice)) return dropped('no valid choice');
  return { state: 'counted', choice: ballot.choice, at: ballot.at };
}

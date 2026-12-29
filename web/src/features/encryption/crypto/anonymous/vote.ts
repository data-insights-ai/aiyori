// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// This device's own vote in an anonymous sealed poll, as it keeps it: the
// key it votes with, its token, and the ballot on its way. It stays on this
// device: in the key backup it would name the ballot's sender to whoever
// opens that. It goes with the poll's secret.
import type { AnonymousBallot } from '../server';
import { type Store, getJson, putJson } from '../store';
import type { Asked } from './token';

/** A ballot of this device as a box holds it. */
export interface Boxed {
  revision: number;
  choice: string[];
}

export interface Vote {
  channelId: string;
  /** The poll's closing time, in milliseconds. */
  closesAt: number;
  /** The voter's key of this poll, both halves in base64. */
  key: string;
  signKey: string;
  /** Until the token is here; erased then, as it ties the token to the
   * request the server saw. */
  asked?: Asked;
  holder?: { randomizer: string; token: string };
  /** The server's answer was no token of the poll's key: this device asks
   * for none again (AnonymousBallots.holder). */
  unsound?: true;
  choice?: string[];
  ballot?: AnonymousBallot;
  /** When to send the ballot; none once it is in the box. */
  due?: number;
  /** The ballot went out at least once, so its revision may be taken. */
  tried?: true;
  /** The last ballot the server said it took, or the closed box showed. */
  taken?: Boxed;
  /** A ballot later than taken went out and no answer came: the server may
   * hold it. */
  unanswered?: true;
  /** The server did not take the ballot: the poll closed before. */
  late?: true;
}

/** The member's own vote as the page shows it. */
export interface MyVote {
  /** What they voted for, as it counts or will: of a change that came too
   * late the vote before it. */
  choice: string[];
  /** cannot: this device holds no secret of the poll. unsound: the server
   * answered its request with no token of the poll's key, which an honest
   * one never does. unfinished: it asked
   * for the token and cast nothing yet. waiting: the ballot goes to the
   * server by itself while Aiyori is open. late: the poll closed before it
   * went. unconfirmed: the poll closed and no answer said whether the
   * server took it, which the count shows. changeWaiting and changeLate: as
   * waiting and late, of a change to a vote the server holds. */
  state:
    | 'none'
    | 'cannot'
    | 'unsound'
    | 'unfinished'
    | 'waiting'
    | 'changeWaiting'
    | 'sent'
    | 'late'
    | 'changeLate'
    | 'unconfirmed';
}

/** How a vote with a ballot stands now. */
export function standing({ choice = [], due, late, closesAt, taken, unanswered }: Vote): MyVote {
  if (due === undefined && !late) return { choice, state: 'sent' };
  if (!late && Date.now() < closesAt) return { choice, state: taken ? 'changeWaiting' : 'waiting' };
  if (unanswered) return { choice, state: 'unconfirmed' };
  return taken ? { choice: taken.choice, state: 'changeLate' } : { choice, state: 'late' };
}

const prefix = 'anonymousVote:';

export const voteOf = (store: Store, pollId: string) => getJson<Vote>(store, prefix + pollId);

export const keepVote = (store: Store, pollId: string, vote: Vote) =>
  putJson(store, prefix + pollId, vote);

/** Notes what the closed box holds of this device, the last word on it. */
export async function settle(store: Store, pollId: string, vote: Vote, boxed: Boxed | undefined) {
  const settled: Vote = { ...vote, ...(boxed ? { taken: boxed } : {}), late: true };
  delete settled.due;
  delete settled.unanswered;
  if (boxed && boxed.revision === vote.ballot?.revision) delete settled.late;
  await keepVote(store, pollId, settled);
}

/** Every vote this device keeps, by poll; those whose poll closed more
 * than a week ago are erased. */
export async function votes(store: Store, now: number): Promise<Map<string, Vote>> {
  const out = new Map<string, Vote>();
  for (const key of await store.keys(prefix)) {
    const vote = await getJson<Vote>(store, key);
    if (!vote) continue;
    if (now - vote.closesAt > 7 * 24 * 60 * 60_000) await store.delete(key);
    else out.set(key.slice(prefix.length), vote);
  }
  return out;
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// This device's own vote in an anonymous sealed poll, as it keeps it: the
// key it votes with, its token, and the ballot on its way. It stays on this
// device: in the key backup it would name the ballot's sender to whoever
// opens that. It goes with the poll's secret.
import type { AnonymousBallot } from '../server';
import { type Store, getJson, putJson } from '../store';
import type { Asked } from './token';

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
  choice?: string[];
  ballot?: AnonymousBallot;
  /** When to send the ballot; none once it is in the box. */
  due?: number;
  /** The ballot went out at least once, so its revision may be taken. */
  tried?: true;
  /** The server took no ballot of it: the poll closed before. */
  late?: true;
}

const prefix = 'anonymousVote:';

export const voteOf = (store: Store, pollId: string) => getJson<Vote>(store, prefix + pollId);

export const keepVote = (store: Store, pollId: string, vote: Vote) =>
  putJson(store, prefix + pollId, vote);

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

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a device counts an anonymous poll's box, from its list alone, so
// every device that lists the same counts the same (docs/explanation/
// documents-and-polls.md, "Anonymous ballots"). A ballot counts with a
// token of the poll's key, once per voter key; a box with more of them
// than members whose device asked for a token holds ballots the server
// signed for nobody, and is refused whole, as nothing tells which.
import { validChoice } from '../ballots';
import { digestOf, fromBase64 } from '../bytes';
import type { AnonymousBallot } from '../server';
import { fingerprint } from '../trust';
import { choiceOf, isSigned } from './box';
import { isToken } from './token';

/** The fewest ballots a result is shown of: with fewer, each voter knows
 * the others'. */
export const fewestShown = 3;

/** A closed poll as this device counts it. */
export type Count =
  | {
      state: 'counted';
      /** Votes by option value. */
      votes: Record<string, number>;
      ballots: number;
      /** Ballots with a token that hold no choice of the poll. */
      spoiled: number;
      /** Accounts deleted since, whose request for a token is gone: that
       * many ballots nobody is known to have asked for. */
      erased: number;
      /** The box's digest, for members to compare. */
      code: string;
      /** This device's ballot is not in the box as it sent it last. */
      mine?: 'missing';
    }
  /** The server signed tokens nobody asked for. */
  | { state: 'stuffed'; ballots: number; asked: number; code: string }
  | { state: 'few' }
  /** This device does not hold the poll's secret. */
  | { state: 'closed' };

interface Poll {
  channelId: string;
  pollId: string;
  secret: Uint8Array;
  publicKey: CryptoKey;
  options: number;
  multiple: boolean;
}

/** The ballots of the box that count as one each: a token of the poll's
 * key, signed by the key it is for, the last revision of each key. */
async function tokened(poll: Poll, listed: readonly AnonymousBallot[]) {
  const byKey = new Map<string, AnonymousBallot>();
  for (const b of listed) {
    const earlier = byKey.get(b.key);
    if (earlier && earlier.revision >= b.revision) continue;
    const { pollId } = poll;
    if (!(await isToken(poll.publicKey, { pollId, key: b.key }, b))) continue;
    if (await isSigned(poll, b)) byKey.set(b.key, b);
  }
  return byKey;
}

/** The digest members compare: the box's ballots in the order of their
 * keys, whatever order the server lists them in. */
const codeOf = async (pollId: string, box: ReadonlyMap<string, AnonymousBallot>) => {
  const rows = [...box.values()]
    .map((b) => [b.key, b.revision, b.nonce, b.ciphertext])
    .sort(([a = ''], [b = '']) => (a < b ? -1 : 1));
  const bytes = new TextEncoder().encode(JSON.stringify([pollId, rows]));
  return fingerprint(fromBase64(await digestOf(bytes)));
};

export async function count(
  poll: Poll,
  box: {
    ballots: readonly AnonymousBallot[];
    /** Members whose device asked for a token, each checked. */
    asked: number;
    erased: number;
  },
  mine: { key: string; revision: number } | undefined,
): Promise<Count> {
  const taken = await tokened(poll, box.ballots);
  const code = await codeOf(poll.pollId, taken);
  if (taken.size > box.asked + box.erased)
    return { state: 'stuffed', ballots: taken.size, asked: box.asked, code };
  if (taken.size < fewestShown) return { state: 'few' };
  const votes: Record<string, number> = {};
  let spoiled = 0;
  for (const b of taken.values()) {
    const choice = await choiceOf(poll, b);
    if (!choice || !validChoice(poll, choice)) {
      spoiled++;
      continue;
    }
    for (const value of choice) votes[value] = (votes[value] ?? 0) + 1;
  }
  const missing = mine && (taken.get(mine.key)?.revision ?? 0) < mine.revision;
  return {
    state: 'counted',
    votes,
    ballots: taken.size,
    spoiled,
    erased: Math.max(0, taken.size - box.asked),
    code,
    ...(missing ? { mine: 'missing' } : {}),
  };
}

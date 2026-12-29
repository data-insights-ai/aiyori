// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a device counts an anonymous poll's box, from its list alone, so
// every device that lists the same counts the same (docs/explanation/
// documents-and-polls.md, "Anonymous ballots"). A ballot counts with a
// token of the poll's key, once per voter key. More of them than members
// proven to have asked for a token may be ballots the server signed for
// nobody, and nothing tells which: the server's word that the requests
// went with deleted accounts is no proof, so a result shows only where the
// lead stands whichever ballots they are, and says how many they are.
import { validChoice } from '../ballots';
import { digestOf, fromBase64 } from '../bytes';
import type { AnonymousBallot } from '../server';
import { fingerprint } from '../trust';
import { choiceOf, isSigned } from './box';
import { isToken } from './token';
import type { Boxed } from './vote';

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
      /** Ballots beyond the members proven to have asked for a token: of
       * accounts deleted since, as the server says, or added by it. */
      unproven: number;
      /** The digest of poll and box, for members to compare. */
      code: string;
      /** The box lacks this device's ballot as the server took it last. */
      mine?: 'missing';
    }
  /** So many members' devices asked for tokens of another poll than this
   * device was shown: the server and a member who sealed the other gave
   * members different ones, which can tell them who voted what. */
  | { state: 'split'; others: number; code: string }
  /** More ballots than proven requests, enough to change the outcome or
   * more than the server accounts for. */
  | { state: 'stuffed'; ballots: number; asked: number; code: string }
  /** Too few for a result. Members who were each shown another poll see
   * this too, so it has the poll's code (pollCode). */
  | { state: 'few'; code: string }
  /** This device does not hold the poll's secret. */
  | { state: 'closed' };

interface Poll {
  channelId: string;
  pollId: string;
  digest: string;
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

/** The digest members compare: the poll as this device was shown it, and
 * the box's ballots in the order of their keys, whatever order the server
 * lists them in. */
const codeOf = async (
  { pollId, digest }: Pick<Poll, 'pollId' | 'digest'>,
  box: ReadonlyMap<string, AnonymousBallot>,
) => {
  const rows = [...box.values()]
    .map((b) => [b.key, b.revision, b.nonce, b.ciphertext])
    .sort(([a = ''], [b = '']) => (a < b ? -1 : 1));
  const bytes = new TextEncoder().encode(JSON.stringify([pollId, digest, rows]));
  return fingerprint(fromBase64(await digestOf(bytes)));
};

/** The code of the poll alone, by which members see before anyone votes
 * that they were shown the same one. */
export const pollCode = (poll: Pick<Poll, 'pollId' | 'digest'>) => codeOf(poll, new Map());

/** How far the leading option is ahead of the next. */
function leadOf(votes: Record<string, number>) {
  const [first = 0, second = 0] = Object.values(votes).sort((a, b) => b - a);
  return first - second;
}

/** Counts the box, and reads this device's own ballot in it. */
export async function count(
  poll: Poll,
  box: {
    ballots: readonly AnonymousBallot[];
    /** Members whose device asked for a token, each checked. */
    asked: number;
    /** Those whose device asked for one of another poll. */
    others: number;
    /** Requests the server says went with their account: its word alone. */
    erased: number;
  },
  mine: { key: string; taken: Boxed | undefined } | undefined,
): Promise<{ result: Count; own: Boxed | undefined }> {
  const taken = await tokened(poll, box.ballots);
  const ballot = mine && taken.get(mine.key);
  const choice = ballot && (await choiceOf(poll, ballot));
  const own = choice && { revision: ballot.revision, choice };
  const result = await tally(poll, taken, box);
  const missing = (own?.revision ?? 0) < (mine?.taken?.revision ?? 0);
  return {
    result: result.state === 'counted' && missing ? { ...result, mine: 'missing' } : result,
    own,
  };
}

async function tally(
  poll: Poll,
  taken: ReadonlyMap<string, AnonymousBallot>,
  box: { asked: number; others: number; erased: number },
): Promise<Count> {
  const code = await codeOf(poll, taken);
  if (box.others > 0) return { state: 'split', others: box.others, code };
  const unproven = Math.max(0, taken.size - box.asked);
  const stuffed = { state: 'stuffed', ballots: taken.size, asked: box.asked, code } as const;
  if (unproven > box.erased) return stuffed;
  if (Math.min(taken.size, box.asked) < fewestShown)
    return { state: 'few', code: await pollCode(poll) };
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
  if (unproven > 0 && leadOf(votes) <= unproven) return stuffed;
  return {
    state: 'counted',
    votes,
    ballots: taken.size,
    spoiled,
    unproven,
    code,
  };
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Members who vote in anonymous sealed polls against the server in memory,
// for the tests beside it. They move the clock, so a test fakes Date
// (movingClock).
import { BallotBox, newBallotKey } from '../../../chat/mocks/pollState';
import { fromBase64, toBase64 } from '../bytes';
import { type PollKeys, pollKeys } from '../groups';
import * as mls from '../mls';
import type { AnonymousBallot } from '../server';
import { World, listed, person } from '../testing';
import { seal } from './box';
import type { Count } from './count';
import { ask, keyOf, unblind } from './token';
import { voteOf } from './vote';

export const channel = crypto.randomUUID();
export const hour = 60 * 60_000;
export type Person = Awaited<ReturnType<typeof person>>;

/** Fakes Date for each test of a file. */
export function movingClock() {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ['Date'] });
  });
  afterEach(() => {
    vi.useRealTimers();
  });
}

export const pass = (ms: number) => vi.setSystemTime(Date.now() + ms);

/** Members of a group, the first of whom posts anonymous polls. */
export async function members(...names: string[]) {
  const w = new World();
  const people: Person[] = [];
  for (const name of names) people.push(await person(w, name));
  w.members.set(channel, new Set(people.map((p) => p.userId)));
  const [author, ...others] = people as [Person, ...Person[]];
  await author.device.send(channel, { text: 'hello', files: [] });
  for (const p of others) await author.device.invite(channel, p.userId);
  return { w, people, author };
}

export type Group = Awaited<ReturnType<typeof members>>;

/** What a poll seals. */
export const lunch = (publicKey: string, votes: 'changeable' | 'final', closesAt: string) => ({
  text: 'Lunch?',
  files: [],
  poll: {
    options: ['Pizza', 'Sushi'],
    multiple: false,
    anonymous: { publicKey, votes, closesAt },
  },
});

/** The author's poll, closing in two hours, read by every device. */
export async function poll(
  { w, people, author }: Group,
  { votes = 'changeable', publicKey }: { votes?: 'changeable' | 'final'; publicKey?: string } = {},
) {
  const key = await newBallotKey();
  w.ballotBoxes.set(key.id, new BallotBox(key));
  const closesAt = new Date(Date.now() + 2 * hour).toISOString();
  const id = await author.device.send(channel, lunch(publicKey ?? key.publicKey, votes, closesAt), {
    sealedPoll: { votes, closesAt, ballot: 'anonymous', keyId: key.id },
  });
  for (const p of people) await p.device.read(channel, listed(w, channel));
  const held = w.anonymousPolls.get(id);
  if (!held) throw new Error('no poll');
  return { id, box: held.box, held, publicKey: key.publicKey };
}

export type Posted = Awaited<ReturnType<typeof poll>>;

/** Moves the clock to the poll's end. */
export const atClosing = ({ held }: { held: { closesAt: number } }) =>
  vi.setSystemTime(held.closesAt);

/** Their open pages send each ballot as its time comes. */
export async function deliver(people: readonly Person[]) {
  for (;;) {
    let next = Number.POSITIVE_INFINITY;
    for (const p of people) next = Math.min(next, (await p.device.anonymous.send()) ?? next);
    if (next === Number.POSITIVE_INFINITY) return;
    vi.setSystemTime(Math.max(Date.now(), next));
  }
}

/** Each votes, and every ballot goes to the box. */
export async function vote(id: string, votes: [Person, string][]) {
  for (const [p, choice] of votes) await p.device.anonymous.vote(channel, id, [choice]);
  await deliver(votes.map(([p]) => p));
}

export const count = (p: Person, id: string) => p.device.anonymous.count(channel, id);

/** The code of a count that has one. */
export const codeOf = (c: Count) => ('code' in c ? c.code : c.state);

/** The poll's keys, which every member's device holds. */
export async function keysOf(p: Person, id: string): Promise<PollKeys> {
  const keys = await pollKeys(p.store, channel, id);
  if (!keys) throw new Error('no keys');
  return keys;
}

/** The key a member's ballot of the poll goes under. */
export const voterKeyOf = async (p: Person, id: string) => (await voteOf(p.store, id))?.key;

/** A token the server signs for a voter key, whoever holds it. */
export async function tokenFor(
  { id, box, publicKey }: Pick<Posted, 'id' | 'box' | 'publicKey'>,
  key: string,
) {
  const signer = await keyOf(publicKey);
  if (!signer) throw new Error('no key');
  const asked = await ask(signer, id, key);
  const signed = await box.sign(asked.blinded);
  const token = await unblind(signer, { pollId: id, key }, asked, signed);
  return { randomizer: asked.randomizer, token };
}

/** A ballot with a token the server signs for nobody that asked, sealed
 * with the keys of a member who helps it. */
export async function stuffed(
  p: Person,
  posted: Pick<Posted, 'id' | 'box' | 'publicKey'>,
  choice: string,
): Promise<AnonymousBallot> {
  const pair = await (await mls.ciphersuite()).signature.keygen();
  const key = toBase64(pair.publicKey);
  const holder = { key, signKey: pair.signKey, ...(await tokenFor(posted, key)) };
  const { secret, digest } = await keysOf(p, posted.id);
  const where = { channelId: channel, pollId: posted.id, digest, secret: fromBase64(secret) };
  return seal(where, holder, 1, [choice]);
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A poll's author and the server together show members different polls
// under one message id, to learn from the key a ballot's token is of, or
// from the options, who voted for what (docs/reference/anonymous-
// ballots.md, "What each party can do"). The author seals one message a
// member and the server lists each member theirs; it signs every ballot
// anew by the key each reader was shown, so the ballots alone show nothing.
import { BallotBox, newBallotKey } from '../../../chat/mocks/pollState';
import { uuidV7 } from '../bytes';
import { Refused, type Server } from '../server';
import { listed } from '../testing';
import { count as countBox } from './count';
import {
  type Group,
  type Person,
  atClosing,
  channel,
  codeOf,
  count,
  deliver,
  hour,
  keysOf,
  lunch,
  members,
  movingClock,
  poll,
  tokenFor,
  voterKeyOf,
} from './testing';
import { isToken, keyOf } from './token';

movingClock();

type Key = Awaited<ReturnType<typeof newBallotKey>>;
type Requests = Awaited<ReturnType<Server['ballotTokens']>>['items'];
type Ballots = Awaited<ReturnType<Server['anonymousBallots']>>['items'];

/** What a member is shown: the key and the options of their poll. */
interface Shown {
  key: Key;
  options: string[];
}

/** Shows each member after the author the poll as given; hide leaves
 * out the requests and ballots of those who were shown another. */
async function split({ w, author, people }: Group, polls: readonly Shown[], hide = false) {
  const victims = people.slice(1);
  const id = uuidV7();
  const closesAt = Date.now() + 2 * hour;
  const requests: Requests = [];
  const ballots: Ballots = [];
  let ciphertext = new Uint8Array();
  const postSealed = author.server.postSealed.bind(author.server);
  author.server.postSealed = (c, m) => {
    ciphertext = new Uint8Array(m.ciphertext);
    return postSealed(c, m);
  };
  for (const [i, victim] of victims.entries()) {
    const shown = polls[i];
    if (!shown) throw new Error('no poll');
    const box = new BallotBox(shown.key);
    const sealed = lunch(shown.key.publicKey, 'final', new Date(closesAt).toISOString());
    // As the author's device does it, but for the id it was to choose.
    const payload = {
      ...sealed,
      v: 2,
      id,
      channelId: channel,
      threadRootId: null,
      seq: 9,
    } as const;
    const post = author.device as unknown as {
      post: (p: unknown, extra: object) => Promise<string>;
    };
    await post.post({ ...payload, poll: { ...sealed.poll, options: shown.options } }, {});
    const seen = await victim.device.read(channel, [{ id, ciphertext }]);
    expect(seen.get(id)).toMatchObject({ state: 'open', sender: { verified: true } });
    const posted = { id, box, publicKey: shown.key.publicKey };
    victim.server.issueBallotToken = async (_, r) => {
      requests.push({ ...r, userId: victim.userId });
      return box.sign(r.blinded);
    };
    victim.server.castAnonymousBallot = (_, b) => Promise.resolve(void ballots.push(b));
    victim.server.ballotTokens = async () => {
      const { digest } = await keysOf(victim, id);
      const items = hide ? requests.filter((r) => r.digest === digest) : requests;
      return { items, erased: 0 };
    };
    victim.server.anonymousBallots = async () => {
      const items: Ballots = [];
      const alike = victims.filter((_, n) => polls[n] === shown);
      const keys = await Promise.all((hide ? alike : victims).map((v) => voterKeyOf(v, id)));
      for (const b of ballots.filter((x) => keys.includes(x.key)))
        items.push({ ...b, ...(await tokenFor(posted, b.key)) });
      return { items, tooFew: false };
    };
  }
  expect(w.messages.filter((m) => m.id === id)).toHaveLength(1);
  return { id, victims, ballots, held: { closesAt } };
}

async function voteAll(id: string, victims: readonly Person[], choices: readonly string[]) {
  for (const [i, v] of victims.entries())
    await v.device.anonymous.vote(channel, id, [choices[i] ?? '1']);
  await deliver(victims);
}

const meals = ['Pizza', 'Sushi'];

/** The boss gives three members a poll with a key of their own each. */
async function keyEach(hide: boolean) {
  const group = await members('boss', 'bob', 'carol', 'dave');
  const keys = [await newBallotKey(), await newBallotKey(), await newBallotKey()];
  const s = await split(
    group,
    keys.map((key) => ({ key, options: meals })),
    hide,
  );
  return { s, keys };
}

test('a key for each member names every voter, and every device says what happened', async () => {
  const { s, keys } = await keyEach(false);
  await voteAll(s.id, s.victims, ['1', '2', '1']);
  // The attack works: each ballot's token is of its voter's key alone.
  for (const b of s.ballots) {
    const named: boolean[] = [];
    for (const k of keys) {
      const signer = await keyOf(k.publicKey);
      named.push(signer !== undefined && (await isToken(signer, { pollId: s.id, key: b.key }, b)));
    }
    expect(named.filter(Boolean)).toHaveLength(1);
  }
  atClosing(s);
  const codes = new Set<string>();
  for (const v of s.victims) {
    const seen = await count(v, s.id);
    expect(seen).toMatchObject({ state: 'split', others: 2 });
    codes.add(codeOf(seen));
  }
  expect(codes.size).toBe(3);
});

test('options in another order for one member are noticed by all', async () => {
  const group = await members('boss', 'bob', 'carol', 'dave');
  const key = await newBallotKey();
  const shown = { key, options: meals };
  const s = await split(group, [{ key, options: meals.toReversed() }, shown, shown]);
  await voteAll(s.id, s.victims, ['1', '1', '1']);
  atClosing(s);
  const others = [];
  for (const v of s.victims) others.push(await count(v, s.id));
  expect(others).toMatchObject([
    { state: 'split', others: 2 },
    { state: 'split', others: 1 },
    { state: 'split', others: 1 },
  ]);
  // It stays, though the server then hides what gave it away.
  const [, honest] = s.victims;
  if (!honest) throw new Error('nobody');
  honest.server.ballotTokens = () => Promise.resolve({ items: [], erased: 0 });
  expect(await count(honest, s.id)).toMatchObject({ state: 'split', others: 1 });
  // One box, two polls: the code tells them apart.
  const [swapped, second, third] = others.map(codeOf);
  expect(second).toBe(third);
  expect(swapped).not.toBe(second);
});

test('a server that hides the other requests gets no result shown to a member alone', async () => {
  const { s } = await keyEach(true);
  // Before anyone votes, comparing the poll's code shows it.
  const open = [];
  for (const v of s.victims) open.push(await v.device.anonymous.code(channel, s.id));
  expect(new Set(open).size).toBe(3);
  await voteAll(s.id, s.victims, ['1', '1', '1']);
  atClosing(s);
  const seen = [];
  for (const v of s.victims) seen.push(await count(v, s.id));
  expect(seen).toEqual(open.map((code) => ({ state: 'few', code })));
});

test('the check code covers the poll as it was shown, not only the box', async () => {
  const publicKey = await keyOf((await newBallotKey()).publicKey);
  if (!publicKey) throw new Error('no key');
  const shown = { channelId: channel, pollId: uuidV7(), publicKey, options: 2, multiple: false };
  const box = { ballots: [], asked: 3, others: 1, erased: 0 };
  const codes = [];
  for (const digest of ['one', 'one', 'two']) {
    const seen = { ...shown, digest, secret: new Uint8Array(32) };
    codes.push(codeOf((await countBox(seen, box, undefined)).result));
  }
  expect(codes[0]).toBe(codes[1]);
  expect(codes[2]).not.toBe(codes[0]);
});

// The limit of what a device sees by itself: a group large enough for a
// result, kept from the others' requests and ballots, has to compare codes.
test('groups of three shown a poll each differ in their check code', async () => {
  const group = await members('boss', 'a', 'b', 'c', 'd', 'e', 'f');
  const key = await newBallotKey();
  const [one, two] = [
    { key, options: meals },
    { key, options: ['Pizza', 'Soup'] },
  ];
  const s = await split(group, [one, one, one, two, two, two], true);
  await voteAll(s.id, s.victims, ['1', '1', '1', '1', '1', '1']);
  const [first, second, , last] = s.victims;
  if (!first || !second || !last) throw new Error('nobody');
  atClosing(s);
  const seen = [await count(first, s.id), await count(second, s.id), await count(last, s.id)];
  expect(seen).toMatchObject([{ votes: { '1': 3 } }, { votes: { '1': 3 } }, { votes: { '1': 3 } }]);
  const [a, b, c] = seen.map(codeOf);
  expect(a).toBe(b);
  expect(c).not.toBe(a);
});

test('no vote where the poll’s sender is not verified', async () => {
  const group = await members('alice', 'bob');
  const [, bob] = group.people as [Person, Person];
  const p = await poll(group);
  const key = `msg:${channel}:${p.id}`;
  const kept = JSON.parse(new TextDecoder().decode(await bob.store.get(key))) as {
    sender: { verified: boolean };
  };
  kept.sender.verified = false;
  await bob.store.put(key, new TextEncoder().encode(JSON.stringify(kept)));
  await expect(bob.device.anonymous.vote(channel, p.id, ['1'])).rejects.toThrow('not verified');
  expect(p.box.requests).toHaveLength(0);
});

test('an honest server signs no token for another poll than its author posted', async () => {
  const group = await members('alice', 'bob');
  const p = await poll(group);
  p.held.digest = 'another';
  await expect(group.author.device.anonymous.vote(channel, p.id, ['1'])).rejects.toThrow(Refused);
  expect(p.box.requests).toHaveLength(0);
});

test('a poll posted again in a later epoch, its answer lost, keeps the keys it was sealed with', async () => {
  const group = await members('alice', 'bob');
  const [alice, bob] = group.people as [Person, Person];
  const key = await newBallotKey();
  group.w.ballotBoxes.set(key.id, new BallotBox(key));
  const closesAt = new Date(Date.now() + 2 * hour).toISOString();
  const content = lunch(key.publicKey, 'final', closesAt);
  const extra = {
    sealedPoll: { votes: 'final', closesAt, ballot: 'anonymous', keyId: key.id },
  } as const;
  const postSealed = alice.server.postSealed.bind(alice.server);
  const post = vi.spyOn(alice.server, 'postSealed').mockImplementationOnce(async (c, m) => {
    await postSealed(c, m);
    throw new Error('the connection is gone');
  });
  await expect(alice.device.send(channel, content, extra)).rejects.toThrow('gone');
  // The group moves on before she tries again.
  group.w.members.get(channel)?.delete(bob.userId);
  await alice.device.channel(channel);
  const id = await alice.device.send(channel, content, extra);
  const [first, again] = post.mock.calls.map(([, m]) => m.epoch);
  expect(again).toBeGreaterThan(first ?? 0);
  await alice.device.anonymous.vote(channel, id, ['1']);
  expect(group.w.anonymousPolls.get(id)?.box.requests).toHaveLength(1);
  expect(listed(group.w, channel).filter((m) => m.id === id)).toHaveLength(1);
});

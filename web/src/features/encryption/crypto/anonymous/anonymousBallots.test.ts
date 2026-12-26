// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Anonymous sealed polls against the server in memory, and what a lying
// server, a lying author or a lying member can do to them (docs/reference/
// anonymous-ballots.md, "What each party can do").
import { BallotBox, newBallotKey } from '../../../chat/mocks/pollState';
import { fromBase64, toBase64 } from '../bytes';
import * as mls from '../mls';
import { type AnonymousBallot, Conflict, Refused } from '../server';
import { World, listed, person, restored } from '../testing';
import { seal } from './box';
import type { Count } from './count';
import { ask, keyOf, unblind } from './token';

const channel = crypto.randomUUID();
const hour = 60 * 60_000;
type Person = Awaited<ReturnType<typeof person>>;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
});
afterEach(() => {
  vi.useRealTimers();
});

const pass = (ms: number) => vi.setSystemTime(Date.now() + ms);

/** Members of a group, the first of whom posts anonymous polls. */
async function members(...names: string[]) {
  const w = new World();
  const people: Person[] = [];
  for (const name of names) people.push(await person(w, name));
  w.members.set(channel, new Set(people.map((p) => p.userId)));
  const [author, ...others] = people as [Person, ...Person[]];
  await author.device.send(channel, { text: 'hello', files: [] });
  for (const p of others) await author.device.invite(channel, p.userId);
  return { w, people, author };
}

/** The author's poll, closing in two hours, read by every device. */
async function poll(
  { w, people, author }: Awaited<ReturnType<typeof members>>,
  { votes = 'changeable', publicKey }: { votes?: 'changeable' | 'final'; publicKey?: string } = {},
) {
  const key = await newBallotKey();
  w.ballotBoxes.set(key.id, new BallotBox(key));
  const closesAt = new Date(Date.now() + 2 * hour).toISOString();
  const anonymous = { publicKey: publicKey ?? key.publicKey, votes, closesAt };
  const id = await author.device.send(
    channel,
    {
      text: 'Lunch?',
      files: [],
      poll: { options: ['Pizza', 'Sushi'], multiple: false, anonymous },
    },
    { sealedPoll: { votes, closesAt, ballot: 'anonymous', keyId: key.id } },
  );
  for (const p of people) await p.device.read(channel, listed(w, channel));
  const held = w.anonymousPolls.get(id);
  if (!held) throw new Error('no poll');
  return { id, box: held.box, held, publicKey: key.publicKey };
}

/** Each votes, and an hour later every ballot is in the box. */
async function vote(id: string, votes: [Person, string][]) {
  for (const [p, choice] of votes) await p.device.anonymous.vote(channel, id, [choice]);
  for (const [p] of votes) await p.device.anonymous.send();
  pass(hour);
  for (const [p] of votes) await p.device.anonymous.send();
}

/** Alice, Bob and a third member, who voted as given in the first's poll. */
async function threeVoted(third: string, choices: [string, string, string]) {
  const group = await members('alice', 'bob', third);
  const people = group.people as [Person, Person, Person];
  const p = await poll(group);
  await vote(
    p.id,
    people.map((who, i): [Person, string] => [who, choices[i] ?? '']),
  );
  return { people, p };
}

const count = (p: Person, id: string) => p.device.anonymous.count(channel, id);

/** The code of a count that has one. */
const codeOf = (c: Count) => ('code' in c ? c.code : c.state);

/** A ballot with a token the server signs for nobody that asked. */
async function stuffed(
  p: Person,
  { id, box, publicKey }: Awaited<ReturnType<typeof poll>>,
  choice: string,
): Promise<AnonymousBallot> {
  const pair = await (await mls.ciphersuite()).signature.keygen();
  const key = toBase64(pair.publicKey);
  const signer = await keyOf(publicKey);
  if (!signer) throw new Error('no key');
  const asked = await ask(signer, id, key);
  const signed = await box.sign(asked.blinded);
  const token = await unblind(signer, { pollId: id, key }, asked, signed);
  // The secret of the poll, which every member's device holds.
  const kept = await p.store.get(`pollKey:${channel}:${id}`);
  const { secret } = JSON.parse(new TextDecoder().decode(kept)) as { secret: string };
  const holder = { key, signKey: pair.signKey, randomizer: asked.randomizer, token };
  const where = { channelId: channel, pollId: id, secret: fromBase64(secret) };
  return seal(where, holder, 1, [choice]);
}

test('members vote and change their vote; each device counts the same', async () => {
  const { people, p } = await threeVoted('carol', ['1', '2', '2']);
  const [alice, bob, carol] = people;
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual({ choice: ['2'], state: 'sent' });
  await bob.device.anonymous.vote(channel, p.id, ['1']);
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual({
    choice: ['1'],
    state: 'waiting',
  });
  pass(hour / 2);
  await bob.device.anonymous.send();
  expect(p.box.ballots).toHaveLength(3);
  expect(await count(alice, p.id)).toEqual({ state: 'closed' });
  pass(hour);
  const counts = [await count(alice, p.id), await count(bob, p.id), await count(carol, p.id)];
  expect(counts[0]).toMatchObject({
    state: 'counted',
    votes: { '1': 2, '2': 1 },
    ballots: 3,
    spoiled: 0,
    unproven: 0,
  });
  expect(counts[0]).not.toHaveProperty('mine');
  expect(counts[1]).toEqual(counts[0]);
  expect(counts[2]).toEqual(counts[0]);
  // Counted once, it stays, whatever the server lists later.
  p.box.ballots.length = 0;
  expect(await count(alice, p.id)).toEqual(counts[0]);
});

test('what the server gets of a request and of a ballot shares nothing, and the device forgets the tie', async () => {
  const group = await members('alice', 'bob');
  const p = await poll(group);
  await group.author.device.anonymous.vote(channel, p.id, ['1']);
  // Voting sends the request alone; the ballot waits.
  expect(p.box.requests).toHaveLength(1);
  expect(p.box.ballots).toHaveLength(0);
  const kept = new TextDecoder().decode(await group.author.store.get(`anonymousVote:${p.id}`));
  expect(kept).not.toContain(p.box.requests[0]?.blinded);
  expect(kept).not.toContain('"inv"');
  await group.author.device.anonymous.send();
  pass(hour);
  await group.author.device.anonymous.send();
  const [request] = p.box.requests;
  const [ballot] = p.box.ballots;
  if (!request || !ballot) throw new Error('nothing sent');
  const known = new Set<unknown>(Object.values(request));
  const { revision, ...sent } = ballot;
  expect(revision).toBe(1);
  for (const value of Object.values(sent)) expect(known.has(value)).toBe(false);
  expect(Object.keys(ballot).sort()).toEqual(
    ['ciphertext', 'key', 'nonce', 'randomizer', 'revision', 'signature', 'token'].sort(),
  );
});

test('a ballot due while the app was closed waits anew, and one too late says so', async () => {
  const group = await members('alice');
  const { author } = group;
  const p = await poll(group);
  await author.device.anonymous.vote(channel, p.id, ['1']);
  // Nobody looked for due ballots until now, past its time.
  pass(hour);
  const next = await author.device.anonymous.send();
  expect(p.box.ballots).toHaveLength(0);
  expect(next).toBeGreaterThan(Date.now());
  pass(2 * hour);
  expect(await author.device.anonymous.send()).toBeUndefined();
  expect(p.box.ballots).toHaveLength(0);
  expect(await author.device.anonymous.mine(channel, p.id)).toEqual({
    choice: ['1'],
    state: 'late',
  });
});

test('a vote changed before its ballot went counts as the first', async () => {
  const group = await members('alice');
  const { author } = group;
  const p = await poll(group);
  await author.device.anonymous.send();
  await author.device.anonymous.vote(channel, p.id, ['1']);
  await author.device.anonymous.vote(channel, p.id, ['2']);
  pass(hour);
  await author.device.anonymous.send();
  expect(p.box.ballots).toMatchObject([{ revision: 1 }]);
});

test('a final vote stands, and the person’s other device gets no second token', async () => {
  const group = await members('alice', 'bob');
  const [alice, bob] = group.people as [Person, Person];
  const p = await poll(group, { votes: 'final' });
  await bob.device.anonymous.vote(channel, p.id, ['1']);
  await expect(bob.device.anonymous.vote(channel, p.id, ['2'])).rejects.toThrow('final');
  // The poll's secret is in no backup: a restored device neither votes nor
  // counts, and says so.
  const { device } = await restored(bob);
  await alice.device.invite(channel, bob.userId);
  await device.read(channel, listed(group.w, channel));
  await expect(device.anonymous.vote(channel, p.id, ['2'])).rejects.toThrow('no secret');
  expect(p.box.requests).toHaveLength(1);
});

test('ballots the server signed for nobody spoil the poll on every device', async () => {
  const { people, p } = await threeVoted('mallory', ['1', '1', '2']);
  const [alice, bob, mallory] = people;
  p.box.ballots.push(await stuffed(mallory, p, '2'));
  pass(hour);
  expect(await count(alice, p.id)).toMatchObject({ state: 'stuffed', ballots: 4, asked: 3 });
  expect(codeOf(await count(bob, p.id))).toBe(codeOf(await count(alice, p.id)));
});

test('requests the server makes up for members who did not ask count for none', async () => {
  const group = await members('alice', 'bob', 'mallory');
  const [alice, bob, mallory] = group.people as [Person, Person, Person];
  const p = await poll(group);
  await vote(p.id, [
    [alice, '1'],
    [mallory, '2'],
  ]);
  p.box.ballots.push(await stuffed(mallory, p, '2'));
  // Mallory's request once more, as Bob's.
  const hers = p.box.requests.find((r) => r.userId === mallory.userId);
  if (!hers) throw new Error('no request');
  p.box.requests.push({ ...hers, userId: bob.userId });
  pass(hour);
  expect(await count(bob, p.id)).toMatchObject({ state: 'stuffed', asked: 2 });
});

test('a ballot without a token of this poll and key does not count', async () => {
  const group = await members('alice', 'bob', 'carol', 'mallory');
  const [alice, bob, carol, mallory] = group.people as [Person, Person, Person, Person];
  const other = await poll(group);
  const p = await poll(group);
  await vote(p.id, [
    [alice, '1'],
    [bob, '1'],
    [carol, '1'],
    [mallory, '2'],
  ]);
  const theirs = p.box.ballots[0];
  if (!theirs) throw new Error('no ballot');
  const own = await stuffed(mallory, p, '2');
  p.box.ballots.push(
    // A token of another poll.
    await stuffed(mallory, other, '2'),
    // Another voter's token, used a second time under a key of her own.
    { ...own, randomizer: theirs.randomizer, token: theirs.token },
    // A voter's own ballot once more, claiming a later revision.
    { ...theirs, revision: 9 },
  );
  pass(hour);
  expect(await count(alice, p.id)).toMatchObject({
    state: 'counted',
    votes: { '1': 3, '2': 1 },
    ballots: 4,
  });
});

test('a device whose ballot is not in the box says so, and lists that differ differ in their code', async () => {
  const group = await members('alice', 'bob', 'carol', 'dave');
  const [alice, bob, carol, dave] = group.people as [Person, Person, Person, Person];
  const p = await poll(group);
  await vote(p.id, [
    [bob, '1'],
    [carol, '1'],
    [dave, '1'],
    [alice, '2'],
  ]);
  pass(hour);
  const honest = await count(bob, p.id);
  // Alice's went in last; the server hides it from her.
  p.box.ballots.pop();
  const cut = await count(alice, p.id);
  expect(cut).toMatchObject({ state: 'counted', votes: { '1': 3 }, mine: 'missing' });
  expect(codeOf(cut)).not.toBe(codeOf(honest));
});

test('only the key sealed in the poll signs its tokens', async () => {
  const group = await members('alice');
  const sealed = (await newBallotKey()).publicKey;
  // The server signs with a key it did not give the author.
  const p = await poll(group, { publicKey: sealed });
  await expect(group.author.device.anonymous.vote(channel, p.id, ['1'])).rejects.toThrow(
    'another key',
  );
  expect(await group.author.device.anonymous.mine(channel, p.id)).toEqual({
    choice: [],
    state: 'unfinished',
  });
});

test('a key of another size or exponent is none', async () => {
  const spki = async (modulusLength: number, exponent: number[]) => {
    const pair = await crypto.subtle.generateKey(
      {
        name: 'RSA-PSS',
        hash: 'SHA-384',
        modulusLength,
        publicExponent: new Uint8Array(exponent),
      },
      true,
      ['sign', 'verify'],
    );
    return toBase64(new Uint8Array(await crypto.subtle.exportKey('spki', pair.publicKey)));
  };
  expect(await keyOf(await spki(2048, [1, 0, 1]))).toBeUndefined();
  expect(await keyOf(await spki(3072, [3]))).toBeUndefined();
  expect(await keyOf('bm8ga2V5')).toBeUndefined();
  expect(await keyOf(await spki(3072, [1, 0, 1]))).toBeDefined();
});

/** Five members voted 1, 1, 1, 1 and as given; the server says it lost the
 * requests of so many of them with their accounts. */
async function requestsLost(lost: number, last: string) {
  const group = await members('alice', 'bob', 'carol', 'dave', 'erin');
  const p = await poll(group);
  await vote(
    p.id,
    group.people.map((who, i): [Person, string] => [who, i < 4 ? '1' : last]),
  );
  p.box.requests.splice(1, lost);
  p.held.erased = lost;
  pass(hour);
  return count(group.author, p.id);
}

test('ballots of deleted accounts count where the lead stands without them, and are named', async () => {
  // 4 to 1: two ballots less leave it ahead.
  expect(await requestsLost(2, '2')).toMatchObject({
    state: 'counted',
    votes: { '1': 4, '2': 1 },
    unproven: 2,
  });
});

test('fewer than three proven requests show no result, however many ballots there are', async () => {
  expect(await requestsLost(3, '1')).toEqual({ state: 'few' });
});

test('a server that explains its own ballots with deleted accounts changes no outcome', async () => {
  const { people, p } = await threeVoted('mallory', ['1', '1', '2']);
  const [alice, , mallory] = people;
  p.box.ballots.push(await stuffed(mallory, p, '2'), await stuffed(mallory, p, '2'));
  p.held.erased = 2;
  pass(hour);
  // 2 to 3 for the other option, by the two that were added.
  expect(await count(alice, p.id)).toMatchObject({ state: 'stuffed', ballots: 5, asked: 3 });
});

/** Alice's vote, whose ballot waits on her device. */
async function waitingBallot() {
  const group = await members('alice');
  const p = await poll(group);
  const { anonymous } = group.author.device;
  await anonymous.vote(channel, p.id, ['1']);
  await anonymous.send();
  return { p, anonymous };
}

// What a proxy, a limit, a slow connection or a release without the route
// answers says nothing of the ballot.
test.each([400, 403, 404, 405, 408, 413, 425, 429, 500, 502, 503, 504])(
  'a ballot answered %i waits and goes later',
  async (status) => {
    const { p, anonymous } = await waitingBallot();
    p.held.refusal = status < 500 ? new Refused(status, 'not now') : new Error('not now');
    pass(hour);
    expect(await anonymous.send()).toBeGreaterThan(Date.now());
    expect(await anonymous.mine(channel, p.id)).toMatchObject({ state: 'waiting' });
    delete p.held.refusal;
    pass((hour * 3) / 4);
    await anonymous.send();
    expect(p.box.ballots).toHaveLength(1);
    expect(await anonymous.mine(channel, p.id)).toMatchObject({ state: 'sent' });
  },
);

test.each<[string, Error]>([
  ['the poll closed or holds another', new Conflict('closed')],
  ['the ballot does not verify', new Refused(422, 'ballot')],
])('a ballot is given up where %s, and the voter is told', async (_, refusal) => {
  const { p, anonymous } = await waitingBallot();
  p.held.refusal = refusal;
  pass(hour);
  expect(await anonymous.send()).toBeUndefined();
  expect(await anonymous.mine(channel, p.id)).toMatchObject({ state: 'late' });
});

test('a result of fewer than three ballots is not shown', async () => {
  const group = await members('alice', 'bob');
  const [alice, bob] = group.people as [Person, Person];
  const p = await poll(group);
  await vote(p.id, [
    [alice, '1'],
    [bob, '2'],
  ]);
  pass(hour);
  expect(await count(alice, p.id)).toEqual({ state: 'few' });
});

test('the poll’s secret goes a week after it closed', async () => {
  const group = await members('alice');
  const p = await poll(group);
  const { store } = group.author;
  expect(await store.get(`pollKey:${channel}:${p.id}`)).toBeDefined();
  pass(9 * 24 * hour);
  expect(await count(group.author, p.id)).toEqual({ state: 'closed' });
  expect(await store.get(`pollKey:${channel}:${p.id}`)).toBeUndefined();
});

test('a device that left the channel keeps no poll’s secret', async () => {
  const group = await members('alice', 'bob');
  const [, bob] = group.people as [Person, Person];
  const p = await poll(group);
  expect(await bob.store.get(`pollKey:${channel}:${p.id}`)).toBeDefined();
  group.w.members.get(channel)?.delete(bob.userId);
  await expect(bob.device.channel(channel)).rejects.toThrow();
  expect(await bob.store.get(`pollKey:${channel}:${p.id}`)).toBeUndefined();
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Anonymous sealed polls against the server in memory, and what a lying
// server, a lying author or a lying member can do to them (docs/reference/
// anonymous-ballots.md, "What each party can do").
import { newBallotKey } from '../../../chat/mocks/pollState';
import { toBase64 } from '../bytes';
import { resultKey } from '../groups';
import { Conflict, Refused } from '../server';
import { listed, restored } from '../testing';
import {
  type Person,
  atClosing,
  channel,
  codeOf,
  count,
  deliver,
  hour,
  keysOf,
  members,
  movingClock,
  pass,
  poll,
  stuffed,
  vote,
  voterKeyOf,
} from './testing';
import { keyOf } from './token';

movingClock();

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

test('members vote and change their vote; each device counts the same', async () => {
  const { people, p } = await threeVoted('carol', ['1', '2', '2']);
  const [alice, bob, carol] = people;
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual({ choice: ['2'], state: 'sent' });
  await bob.device.anonymous.vote(channel, p.id, ['1']);
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual({
    choice: ['1'],
    state: 'changeWaiting',
  });
  await deliver([bob]);
  expect(p.box.ballots).toHaveLength(3);
  expect(await count(alice, p.id)).toEqual({ state: 'closed' });
  atClosing(p);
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
  await deliver([group.author]);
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

test('ballots that came due while the machine slept wait anew, each on its own', async () => {
  const group = await members('alice');
  const { anonymous } = group.author.device;
  const [one, two] = [await poll(group), await poll(group)];
  for (const p of [one, two]) await anonymous.vote(channel, p.id, ['1']);
  // The page looks and sets its timer; the lid is closed until after both
  // were due, by more than a timer may be late.
  const due = (await anonymous.send()) ?? 0;
  pass(hour + 5 * 60_000);
  const next = (await anonymous.send()) ?? 0;
  expect([...one.box.ballots, ...two.box.ballots]).toHaveLength(0);
  expect(next).toBeGreaterThan(Date.now());
  expect(next).not.toBe(due);
  await deliver([group.author]);
  expect([...one.box.ballots, ...two.box.ballots]).toHaveLength(2);
});

test('a timer a browser holds back for a minute still sends', async () => {
  const group = await members('alice');
  const { anonymous } = group.author.device;
  const p = await poll(group);
  await anonymous.vote(channel, p.id, ['1']);
  vi.setSystemTime(((await anonymous.send()) ?? 0) + 60_000);
  await anonymous.send();
  expect(p.box.ballots).toHaveLength(1);
});

test('two polls of one epoch have secrets of their own, and neither is the epoch’s', async () => {
  const group = await members('alice');
  const [one, two] = [await poll(group), await poll(group)];
  const { store } = group.author;
  const stored = async (key: string) => new TextDecoder().decode(await store.get(key));
  const kept = [
    await stored(`pollKey:${channel}:${one.id}`),
    await stored(`pollKey:${channel}:${two.id}`),
  ];
  const [a, b] = [await keysOf(group.author, one.id), await keysOf(group.author, two.id)];
  expect(a.secret).not.toBe(b.secret);
  expect(a.digest).not.toBe(b.digest);
  const epochs = await store.keys(`anonymous ballotKey:${channel}`);
  expect(epochs).not.toHaveLength(0);
  for (const key of epochs) {
    const { secret } = JSON.parse(await stored(key)) as { secret: string };
    for (const k of kept) expect(k).not.toContain(secret);
  }
});

test('a vote changed before its ballot went counts as the first', async () => {
  const group = await members('alice');
  const { author } = group;
  const p = await poll(group);
  // The first asks for the token; a changed vote asks for nothing.
  expect(await author.device.anonymous.vote(channel, p.id, ['1'])).toBe(true);
  expect(await author.device.anonymous.vote(channel, p.id, ['2'])).toBe(false);
  await deliver([author]);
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
  atClosing(p);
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
  atClosing(p);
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
  atClosing(p);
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
  atClosing(p);
  const honest = await count(bob, p.id);
  // The server hides Alice's from her.
  const hers = await voterKeyOf(alice, p.id);
  p.box.ballots.splice(
    p.box.ballots.findIndex((b) => b.key === hers),
    1,
  );
  const cut = await count(alice, p.id);
  expect(cut).toMatchObject({ state: 'counted', votes: { '1': 3 }, mine: 'missing' });
  expect(codeOf(cut)).not.toBe(codeOf(honest));
});

test('only the key sealed in the poll signs its tokens', async () => {
  const group = await members('alice');
  const sealed = (await newBallotKey()).publicKey;
  // The server signs with a key it did not give the author.
  const p = await poll(group, { publicKey: sealed });
  const { anonymous } = group.author.device;
  const asked = vi.spyOn(group.author.server, 'issueBallotToken');
  // Used, a ballot could be told by a key made for it; asked for again, the
  // server would learn more of a key that is unsound anyway.
  for (let i = 0; i < 2; i++)
    await expect(anonymous.vote(channel, p.id, ['1'])).rejects.toThrow('another key');
  expect(asked).toHaveBeenCalledTimes(1);
  expect(await anonymous.send()).toBeUndefined();
  expect(p.box.ballots).toHaveLength(0);
  expect(await anonymous.mine(channel, p.id)).toEqual({ choice: [], state: 'unsound' });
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
  atClosing(p);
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
  expect(await requestsLost(3, '1')).toMatchObject({ state: 'few' });
});

test('a server that explains its own ballots with deleted accounts changes no outcome', async () => {
  const { people, p } = await threeVoted('mallory', ['1', '1', '2']);
  const [alice, , mallory] = people;
  p.box.ballots.push(await stuffed(mallory, p, '2'), await stuffed(mallory, p, '2'));
  p.held.erased = 2;
  atClosing(p);
  // 2 to 3 for the other option, by the two that were added.
  expect(await count(alice, p.id)).toMatchObject({ state: 'stuffed', ballots: 5, asked: 3 });
});

/** Alice's vote, whose ballot waits on her device until due. */
async function waitingBallot() {
  const group = await members('alice');
  const p = await poll(group);
  const { anonymous } = group.author.device;
  await anonymous.vote(channel, p.id, ['1']);
  const due = (await anonymous.send()) ?? 0;
  return { p, anonymous, due, author: group.author };
}

// What a proxy, a limit, a slow connection or a release without the route
// answers says nothing of the ballot.
test.each([400, 403, 404, 405, 408, 413, 425, 429, 500, 502, 503, 504])(
  'a ballot answered %i waits and goes later',
  async (status) => {
    const { p, anonymous, due, author } = await waitingBallot();
    p.held.refusal = status < 500 ? new Refused(status, 'not now') : new Error('not now');
    vi.setSystemTime(due);
    expect(await anonymous.send()).toBeGreaterThan(Date.now());
    expect(await anonymous.mine(channel, p.id)).toMatchObject({ state: 'waiting' });
    delete p.held.refusal;
    await deliver([author]);
    expect(p.box.ballots).toHaveLength(1);
    expect(await anonymous.mine(channel, p.id)).toMatchObject({ state: 'sent' });
  },
);

test.each<[string, Error]>([
  ['the poll closed or holds another', new Conflict('closed')],
  ['the ballot does not verify', new Refused(422, 'ballot')],
])('a ballot is given up where %s, and the voter is told', async (_, refusal) => {
  const { p, anonymous, due } = await waitingBallot();
  p.held.refusal = refusal;
  vi.setSystemTime(due);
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
  atClosing(p);
  const seen = await count(alice, p.id);
  // Of the poll alone: the same before and after, and on every device.
  const code = await alice.device.anonymous.code(channel, p.id);
  expect(seen).toEqual({ state: 'few', code });
  expect(code).toMatch(/^(\d{5} ?){12}$/);
});

test('a changed vote that comes too late leaves the earlier one, and the page says so', async () => {
  const { people, p } = await threeVoted('carol', ['1', '1', '1']);
  const [alice, bob] = people;
  await bob.device.anonymous.vote(channel, p.id, ['2']);
  atClosing(p);
  await bob.device.anonymous.send();
  const earlier = { choice: ['1'], state: 'changeLate' };
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual(earlier);
  expect(await count(bob, p.id)).toMatchObject({ state: 'counted', votes: { '1': 3 } });
  expect(await count(bob, p.id)).not.toHaveProperty('mine');
  expect(codeOf(await count(bob, p.id))).toBe(codeOf(await count(alice, p.id)));
  expect(await bob.device.anonymous.mine(channel, p.id)).toEqual(earlier);
});

/** Bob's changed vote, on whose sending the poll closed without an answer;
 * arrived: the server stored it. */
async function unanswered(arrived: boolean) {
  const { people, p } = await threeVoted('carol', ['1', '1', '1']);
  const [, bob] = people;
  await bob.device.anonymous.vote(channel, p.id, ['2']);
  const cast = bob.server.castAnonymousBallot.bind(bob.server);
  bob.server.castAnonymousBallot = async (id, ballot) => {
    if (arrived) await cast(id, ballot);
    throw new Error('the connection is gone');
  };
  vi.setSystemTime((await bob.device.anonymous.send()) ?? 0);
  await bob.device.anonymous.send();
  atClosing(p);
  await bob.device.anonymous.send();
  const before = await bob.device.anonymous.mine(channel, p.id);
  const counted = await count(bob, p.id);
  return { before, counted, after: await bob.device.anonymous.mine(channel, p.id) };
}

test.each([
  ['arrived', true, { '1': 2, '2': 1 }, { choice: ['2'], state: 'sent' }],
  ['did not', false, { '1': 3 }, { choice: ['1'], state: 'changeLate' }],
])(
  'a ballot no answer came to is found out by the count: it %s',
  async (_, arrived, votes, mine) => {
    const { before, counted, after } = await unanswered(arrived);
    expect(before).toEqual({ choice: ['2'], state: 'unconfirmed' });
    expect(counted).toMatchObject({ state: 'counted', votes });
    expect(counted).not.toHaveProperty('mine');
    expect(after).toEqual(mine);
  },
);

// No device but the voters' own can notice it (docs/reference/anonymous-
// ballots.md, "Known limits").
test('votes the server and a member replace are missing on their voters’ devices', async () => {
  const group = await members('alice', 'bob', 'carol', 'mallory');
  const [alice, , carol, mallory] = group.people as [Person, Person, Person, Person];
  const p = await poll(group);
  await vote(
    p.id,
    group.people.map((who): [Person, string] => [who, who === mallory ? '2' : '1']),
  );
  const hers = await voterKeyOf(alice, p.id);
  p.box.ballots.splice(
    p.box.ballots.findIndex((b) => b.key === hers),
    1,
    await stuffed(mallory, p, '2'),
  );
  atClosing(p);
  const seen = await count(carol, p.id);
  expect(seen).toMatchObject({ state: 'counted', votes: { '1': 2, '2': 2 }, unproven: 0 });
  expect(seen).not.toHaveProperty('mine');
  expect(await count(alice, p.id)).toMatchObject({ mine: 'missing', code: codeOf(seen) });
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

test('a device that left the channel keeps no poll’s secret and no result', async () => {
  const group = await members('alice', 'bob');
  const [, bob] = group.people as [Person, Person];
  const p = await poll(group);
  expect(await bob.store.get(`pollKey:${channel}:${p.id}`)).toBeDefined();
  await bob.store.put(resultKey(channel, p.id), new Uint8Array([1]));
  group.w.members.get(channel)?.delete(bob.userId);
  await expect(bob.device.channel(channel)).rejects.toThrow();
  expect(await bob.store.get(resultKey(channel, p.id))).toBeUndefined();
  expect(await bob.store.get(`pollKey:${channel}:${p.id}`)).toBeUndefined();
});

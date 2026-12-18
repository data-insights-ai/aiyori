// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's ballots on the server in memory: each member's device
// seals its own, every device opens them with the sender the group names,
// whatever its voter wrote since, a replayed ciphertext still names its
// sealer, changed or foreign bytes are no ballot, a device that joined
// later cannot open what was cast before, and the key backup brings a
// person's ballots to their restored device.
import * as account from '../account';
import { toBase64 } from '../bytes';
import type { Client } from '../client';
import { decodePayload } from '../payload';
import { World, enroll, listed, person } from '../testing';
import { decodeBallot } from './ballots';

const channel = crypto.randomUUID();

function ballotsOf(w: World, pollId: string) {
  const listed = w.ballots.get(pollId) ?? [];
  w.ballots.set(pollId, listed);
  return listed;
}

async function open(c: Client, w: World, pollId: string) {
  const rows = ballotsOf(w, pollId);
  const opened = await c.ballots.open(
    channel,
    rows.map((b) => toBase64(b.ciphertext)),
  );
  return rows.map((b, i) => {
    const o = opened[i];
    return o?.state === 'open'
      ? `${b.userId === o.sender.userId ? 'own' : 'other'}:${o.ballot.choice.join()}`
      : o?.state;
  });
}

/** Alice and the others as members of the channel, those Alice adds to
 * its group, and her poll on lunch. */
async function lunch(names: string[], added: number, votes: 'changeable' | 'final') {
  const w = new World();
  const people = [];
  for (const name of ['alice', ...names]) people.push(await person(w, name));
  const [alice] = people;
  if (!alice) throw new Error('no alice');
  w.members.set(channel, new Set(people.map((p) => p.userId)));
  await alice.device.send(channel, { text: 'hello', files: [] });
  for (const p of people.slice(1, added + 1)) await alice.device.invite(channel, p.userId);
  const pollId = await alice.device.send(
    channel,
    { text: 'Lunch?', files: [], poll: { options: ['Pizza', 'Sushi'], multiple: false } },
    { sealedPoll: { votes } },
  );
  return { w, people, pollId };
}

/** Alice votes Sushi; her ballot's ciphertext as the server keeps it. */
async function alicesBallot(w: World, people: { device: Client }[], pollId: string) {
  await people[0]?.device.ballots.cast(channel, pollId, ['2'], false);
  const hers = ballotsOf(w, pollId)[0];
  if (!hers) throw new Error('no ballot');
  return hers.ciphertext;
}

test('members seal their ballots; each device opens all of them alike', async () => {
  const { w, people, pollId } = await lunch(['bob', 'carol'], 1, 'changeable');
  const [alice, bob, carol] = people;
  if (!alice || !bob || !carol) throw new Error('nobody');
  const read = await bob.device.read(channel, listed(w, channel));
  expect(read.get(pollId)).toMatchObject({
    state: 'open',
    payload: { text: 'Lunch?', poll: { options: ['Pizza', 'Sushi'], multiple: false } },
  });

  await alice.device.ballots.cast(channel, pollId, ['1'], false);
  await bob.device.ballots.cast(channel, pollId, ['2'], false);
  await expect(bob.device.ballots.cast(channel, pollId, ['1'], false)).rejects.toThrow('conflict');
  await bob.device.ballots.cast(channel, pollId, ['1'], true);
  expect(await open(alice.device, w, pollId)).toEqual(['own:1', 'own:1']);
  expect(await open(bob.device, w, pollId)).toEqual(['own:1', 'own:1']);
  // Opened once, kept: MLS opens a ciphertext only once.
  expect(await open(bob.device, w, pollId)).toEqual(['own:1', 'own:1']);

  // Carol's device comes into the group after the ballots: it cannot open
  // them, and says so rather than guessing.
  await alice.device.invite(channel, carol.userId);
  expect(await open(carol.device, w, pollId)).toEqual(['unopened', 'unopened']);
});

test('a message’s ciphertext cast as a ballot is no ballot, and the message still opens', async () => {
  const { w, people, pollId } = await lunch(['bob', 'mallory'], 2, 'final');
  const [alice, bob, mallory] = people;
  if (!alice || !bob || !mallory) throw new Error('nobody');
  const secretId = await alice.device.send(channel, { text: 'the secret', files: [] });
  const secret = w.messages.find((m) => m.id === secretId);
  if (!secret) throw new Error('no message');
  // Mallory hands in the message's ciphertext as her ballot. Bob's device
  // lists the ballots before it opened the message.
  ballotsOf(w, pollId).push({ userId: mallory.userId, ciphertext: secret.ciphertext });
  expect(await open(bob.device, w, pollId)).toEqual(['notBallot']);
  const read = await bob.device.read(channel, listed(w, channel));
  expect(read.get(secretId)).toMatchObject({ state: 'open', payload: { text: 'the secret' } });
  expect(await open(bob.device, w, pollId)).toEqual(['notBallot']);
});

test('ballots open after their voter wrote on past the message ratchet’s window, alike on each device', async () => {
  const { w, people, pollId } = await lunch(['bob'], 1, 'changeable');
  const [alice, bob] = people;
  if (!alice || !bob) throw new Error('nobody');
  // While Bob is away, Alice votes in eleven more polls, changes her vote
  // and writes; Bob's device then reads her messages first, past more
  // than ten generations of her sender ratchet.
  const polls = [pollId];
  for (let i = 0; i < 11; i++)
    polls.push(
      await alice.device.send(
        channel,
        { text: `Poll ${String(i)}`, files: [], poll: { options: ['A', 'B'], multiple: false } },
        { sealedPoll: { votes: 'changeable' } },
      ),
    );
  for (const p of polls) await alice.device.ballots.cast(channel, p, ['1'], false);
  await alice.device.ballots.cast(channel, pollId, ['2'], true);
  await bob.device.ballots.cast(channel, pollId, ['1'], false);
  await bob.device.ballots.cast(channel, pollId, ['2'], true);
  for (let i = 0; i < 12; i++) await alice.device.send(channel, { text: String(i), files: [] });
  await bob.device.read(channel, listed(w, channel));
  for (const p of polls) {
    const onBob = await open(bob.device, w, p);
    expect(onBob).toEqual(p === pollId ? ['own:2', 'own:2'] : ['own:1']);
    expect(await open(alice.device, w, p)).toEqual(onBob);
  }
});

test('a ballot whose bytes were changed is no ballot', async () => {
  const { w, people, pollId } = await lunch(['bob'], 1, 'final');
  const [, bob] = people;
  if (!bob) throw new Error('nobody');
  const hers = await alicesBallot(w, people, pollId);
  const env = JSON.parse(new TextDecoder().decode(hers)) as { c: string };
  const listedBallot = ballotsOf(w, pollId)[0];
  if (!listedBallot) throw new Error('no ballot');
  listedBallot.ciphertext = new TextEncoder().encode(
    JSON.stringify({ ...env, c: `${env.c.startsWith('A') ? 'B' : 'A'}${env.c.slice(1)}` }),
  );
  expect(await open(bob.device, w, pollId)).toEqual(['notBallot']);
});

test('a person’s restored device knows the ballots another of their devices opened', async () => {
  const { w, people, pollId } = await lunch(['bob'], 1, 'final');
  const [alice, bob] = people;
  if (!alice || !bob) throw new Error('nobody');
  await alicesBallot(w, people, pollId);
  await bob.device.ballots.cast(channel, pollId, ['1'], false);
  expect(await open(alice.device, w, pollId)).toEqual(['own:2', 'own:1']);
  const opened = await account.recover(alice.server, { code: alice.keys.code });
  const phone = await enroll(alice.server, {
    userId: alice.userId,
    identitySignKey: opened.identity.signKey,
    backup: opened.backup,
    name: 'alice phone',
  });
  await phone.ballots.restore(opened.ballots);
  expect(await open(phone, w, pollId)).toEqual(['own:2', 'own:1']);
});

test('a ballot’s ciphertext posted as a message shows no message, and the ballot still counts', async () => {
  const { w, people, pollId } = await lunch(['bob', 'mallory'], 2, 'final');
  const [, bob, mallory] = people;
  if (!bob || !mallory) throw new Error('nobody');
  const hers = await alicesBallot(w, people, pollId);
  // Mallory posts Alice's ballot as a message of hers; Bob's device lists
  // the messages before the ballots.
  const id = crypto.randomUUID();
  const epoch = w.groups.get(channel)?.epoch ?? 0;
  w.messages.push({ id, channelId: channel, authorId: mallory.userId, ciphertext: hers, epoch });
  const read = await bob.device.read(channel, listed(w, channel));
  expect(read.get(id)?.state).not.toBe('open');
  expect(await open(bob.device, w, pollId)).toEqual(['own:2']);
});

test('a ballot’s plaintext and a message’s are told apart by their kind', () => {
  const bytes = (o: object) => new TextEncoder().encode(JSON.stringify(o));
  const place = { id: 'm', channelId: channel, threadRootId: null, seq: 1 };
  const message = { v: 2, kind: 'message', text: 'hi', files: [], ...place };
  const ballot = { v: 1, kind: 'ballot', pollId: 'p', choice: ['1'], at: 1 };
  expect(decodePayload(bytes(message))).toMatchObject({ text: 'hi' });
  expect(decodeBallot(bytes(message))).toBeUndefined();
  expect(decodeBallot(bytes(ballot))).toMatchObject({ pollId: 'p' });
  expect(decodePayload(bytes({ ...ballot, ...message, kind: 'ballot' }))).toBeUndefined();
  // Messages sealed before the kind was named still open.
  const older: Record<string, unknown> = { ...message };
  delete older.kind;
  expect(decodePayload(bytes(older))).toMatchObject({ text: 'hi' });
});

test('a ballot a member replays under their name still names its sealer', async () => {
  const { w, people, pollId } = await lunch(['mallory'], 1, 'final');
  const [, mallory] = people;
  if (!mallory) throw new Error('nobody');
  const hers = await alicesBallot(w, people, pollId);
  ballotsOf(w, pollId).push({ userId: mallory.userId, ciphertext: hers });
  expect(await open(mallory.device, w, pollId)).toEqual(['own:2', 'other:2']);
});

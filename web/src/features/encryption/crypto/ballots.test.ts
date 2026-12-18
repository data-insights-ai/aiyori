// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's ballots on the server in memory: each member's device
// seals its own, every device opens them with the sender the group names,
// a replayed ciphertext still names its sealer, and a device that joined
// later cannot open what was cast before.
import { decodeBallot } from './ballots';
import { toBase64 } from './bytes';
import { decodePayload } from './payload';
import type { Client } from './client';
import { World, listed, person } from './testing';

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
  // Opened, it is no ballot: the ratchet stays where it was.
  expect(await open(bob.device, w, pollId)).toEqual(['unopened']);
  const read = await bob.device.read(channel, listed(w, channel));
  expect(read.get(secretId)).toMatchObject({ state: 'open', payload: { text: 'the secret' } });
  // Listed as a message, it is not opened as a ballot again, and is none.
  expect(await open(bob.device, w, pollId)).toEqual(['notBallot']);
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

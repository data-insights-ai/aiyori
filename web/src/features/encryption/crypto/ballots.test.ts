// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll's ballots on the server in memory: each member's device
// seals its own, every device opens them with the sender the group names,
// a replayed ciphertext still names its sealer, and a device that joined
// later cannot open what was cast before.
import { toBase64 } from './bytes';
import type { Client } from './client';
import { World, listed, person } from './testing';

const channel = crypto.randomUUID();

const ballotsOf = (w: World, pollId: string) => w.ballots.get(pollId) ?? [];

async function open(c: Client, w: World, pollId: string) {
  const rows = ballotsOf(w, pollId);
  const opened = await c.ballots.open(
    channel,
    rows.map((b) => toBase64(b.ciphertext)),
  );
  return rows.map((b, i) => {
    const o = opened[i];
    return o?.state === 'open'
      ? `${b.userId === o.sender.userId ? 'own' : 'other'}:${o.ballot?.choice.join() ?? '-'}`
      : 'unopened';
  });
}

test('members seal their ballots; each device opens all of them alike', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  const carol = await person(w, 'carol');
  w.members.set(channel, new Set([alice.userId, bob.userId, carol.userId]));
  await alice.device.send(channel, { text: 'hello', files: [] });
  await alice.device.invite(channel, bob.userId);
  const pollId = await alice.device.send(
    channel,
    { text: 'Lunch?', files: [], poll: { options: ['Pizza', 'Sushi'], multiple: false } },
    { sealedPoll: { votes: 'changeable' } },
  );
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

test('a ballot a member replays under their name still names its sealer', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const mallory = await person(w, 'mallory');
  w.members.set(channel, new Set([alice.userId, mallory.userId]));
  await alice.device.send(channel, { text: 'hello', files: [] });
  await alice.device.invite(channel, mallory.userId);
  const pollId = await alice.device.send(
    channel,
    { text: 'Lunch?', files: [], poll: { options: ['Pizza', 'Sushi'], multiple: false } },
    { sealedPoll: { votes: 'final' } },
  );
  await alice.device.ballots.cast(channel, pollId, ['2'], false);
  const [hers] = ballotsOf(w, pollId);
  if (!hers) throw new Error('no ballot');
  ballotsOf(w, pollId).push({ userId: mallory.userId, ciphertext: hers.ciphertext });
  expect(await open(mallory.device, w, pollId)).toEqual(['own:2', 'other:2']);
});

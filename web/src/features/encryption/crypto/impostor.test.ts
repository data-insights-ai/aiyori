// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A leaf that names a member's device and signs with another key (ADR
// 0006's threat model): MLS takes any credential, so each browser holds a
// leaf to the key its device was certified with. Such a leaf is nobody:
// nothing it seals opens as the member's, it brings nobody in and removes
// nobody unflagged, and no device writes while it is in the group.
import * as account from './account';
import { toBase64 } from './bytes';
import { seal } from './ballots/seal';
import * as mls from './mls';
import { Untrusted } from './groups/membership';
import { World, listed, person, text } from './testing';
import { newDevice } from './testing/devices';
import { type Impostor, anyone, impostor, postAs, slip } from './testing/impostor';

const c = crypto.randomUUID();
type Someone = Awaited<ReturnType<typeof person>>;

/** Alice and Bob in the channel's group, in step. */
async function two() {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  w.members.set(c, new Set([alice.userId, bob.userId]));
  await alice.device.send(c, text('opening'));
  await alice.device.invite(c, bob.userId);
  await bob.device.read(c, listed(w, c));
  return { w, alice, bob };
}

const read = async (p: Someone, w: World, id: string) =>
  (await p.device.read(c, listed(w, c))).get(id);

const ballotsSeen = async (p: Someone, w: World, pollId: string) => {
  const poll = w.messages.find((m) => m.id === pollId);
  if (!poll) throw new Error('no poll');
  return p.device.ballots.open(
    c,
    { id: pollId, ciphertext: toBase64(poll.ciphertext), options: 2, multiple: false },
    (w.ballots.get(pollId) ?? []).map((b) => ({
      userId: b.userId,
      ciphertext: toBase64(b.ciphertext),
    })),
  );
};

/** A ballot the impostor's leaf seals, listed as the named person's. */
async function castAs(w: World, i: Impostor, pollId: string) {
  const leaf = mls
    .leaves(i.state)
    .find((l) => toBase64(l.signatureKey) === toBase64(i.keys.publicKey));
  if (!leaf) throw new Error('no leaf');
  const ballot = { v: 1, kind: 'ballot', pollId, choice: ['2'], at: 1 };
  const sealed = await seal(
    c,
    i.state,
    { leaf: leaf.leaf, signKey: i.keys.signKey },
    new TextEncoder().encode(JSON.stringify(ballot)),
  );
  w.ballots.set(pollId, [{ userId: i.keys.userId, ciphertext: sealed.bytes }]);
}

const lunch = (p: Someone) =>
  p.device.send(
    c,
    { text: 'Lunch?', files: [], poll: { options: ['Pizza', 'Sushi'], multiple: false } },
    { sealedPoll: { votes: 'final' } },
  );

describe.each(['beside', 'inPlace'] as const)('a leaf %s a device it names', (where) => {
  test('writes no message as that device’s person, nor a file key', async () => {
    const { w, alice, bob } = await two();
    const i = await impostor(w, c, alice.device.device, where);
    const forged = await postAs(w, c, i.state, {
      authorId: alice.userId,
      text: 'pay this',
      files: [{ attachmentId: 'f', key: 'k' }],
    });
    expect(await read(bob, w, forged.id)).toEqual({ state: 'notYet' });
    // Not after the leaf is gone, nor on Alice's own device either.
    expect(await read(bob, w, forged.id)).toEqual({ state: 'notYet' });
    expect(await read(alice, w, forged.id)).toEqual({ state: 'notYet' });
  });

  test('votes in no poll as that person', async () => {
    const { w, alice, bob } = await two();
    const pollId = await lunch(alice);
    const i = await impostor(w, c, alice.device.device, where);
    await castAs(w, i, pollId);
    expect(await ballotsSeen(bob, w, pollId)).toEqual([{ state: 'dropped', why: 'no ballot' }]);
  });

  test('is flagged as it joins, and nobody writes while the server keeps it', async () => {
    const { w, alice, bob } = await two();
    await impostor(w, c, alice.device.device, where);
    const before = w.messages.length;
    await expect(bob.device.send(c, text('secret'))).rejects.toThrow(Untrusted);
    expect(w.messages).toHaveLength(before);
    expect((await bob.device.channel(c))?.log.at(-1)).toMatchObject({
      kind: where === 'beside' ? 'joined' : 'removed',
      userId: alice.userId,
      allowed: false,
    });
  });

  test('brings nobody into the group in that person’s name', async () => {
    const { w, alice, bob } = await two();
    const mallory = await person(w, 'mallory');
    w.members.get(c)?.add(mallory.userId);
    const i = await impostor(w, c, alice.device.device, where);
    const reader = await letIn(w, i, mallory);
    // Mallory's leaf then takes the impostor out again, so that every leaf
    // left is a certified device's.
    const at = mls
      .leaves(reader)
      .find((l) => toBase64(l.signatureKey) === toBase64(i.keys.publicKey));
    const out = await mls.commit(await anyone(), reader, [], [at?.leaf ?? -1]);
    slip(w, c, out.commit, { deviceId: mallory.device.device.deviceId, groupInfo: out.groupInfo });
    const before = w.messages.length;
    const sent = await bob.device.send(c, text('secret')).catch((e: unknown) => e);
    const state = await bob.device.channel(c);
    expect(state?.people).not.toContain(mallory.userId);
    expect(state?.log.find((x) => x.kind === 'added' && x.userId === mallory.userId)).toMatchObject(
      {
        by: alice.userId,
        allowed: false,
      },
    );
    // Nothing Bob wrote opens with what Mallory's device holds.
    for (const m of w.messages.slice(before))
      await expect(mls.decrypt(await anyone(), out.state, m.ciphertext)).rejects.toThrow();
    expect(sent).toBeInstanceOf(Untrusted);
  });
});

/** The impostor adds a device of the person, who joins by its welcome
 * whatever the tree holds; the state that device reads with. */
async function letIn(w: World, i: Impostor, p: Someone) {
  const [kp] = await mls.keyPackages(p.device.device, 1);
  if (!kp) throw new Error('no KeyPackage');
  const added = await mls.commit(await anyone(), i.state, [kp.public], []);
  slip(w, c, added.commit, { deviceId: i.keys.deviceId, groupInfo: added.groupInfo });
  w.groups.get(c)?.seats.add(p.device.device.deviceId);
  return (await mls.joinByWelcome(await anyone(), added.welcome ?? new Uint8Array(), kp)).state;
}

test('a leaf naming a member’s device removes another device of theirs only flagged', async () => {
  const { w, alice, bob } = await two();
  const i = await impostor(w, c, alice.device.device);
  const real = mls
    .leaves(i.state)
    .find((l) => toBase64(l.signatureKey) === toBase64(alice.device.device.publicKey));
  const out = await mls.commit(await anyone(), i.state, [], [real?.leaf ?? -1]);
  slip(w, c, out.commit, { deviceId: i.keys.deviceId, groupInfo: out.groupInfo });
  await bob.device.read(c, listed(w, c));
  expect((await bob.device.channel(c))?.log.find((x) => x.kind === 'removed')).toMatchObject({
    userId: alice.userId,
    allowed: false,
  });
});

test.each([
  ['in the group', true],
  ['not in the group', false],
])(
  'a member’s add of a leaf naming a device of someone %s with another key is flagged',
  async (_, inGroup) => {
    const { w, alice, bob } = await two();
    const carol = await person(w, 'carol');
    w.members.get(c)?.add(carol.userId);
    if (inGroup) await alice.device.invite(c, carol.userId);
    await alice.device.read(c, listed(w, c));
    const stored = await alice.store.get(`group:${c}`);
    if (!stored) throw new Error('alice is not in the group');
    const pair = await (await mls.ciphersuite()).signature.keygen();
    // A certified device of hers not in the group yet: MLS itself refuses
    // to add one that is.
    const phone = await newDevice(carol, await account.recover(carol.server, { prf: carol.prf }));
    const { userId, deviceId } = phone.device;
    const [kp] = await mls.keyPackages({ userId, deviceId, ...pair }, 1);
    if (!kp) throw new Error('no KeyPackage');
    // Alice, whom Bob trusts, breaks the rules with her own device.
    const added = await mls.commit(await anyone(), mls.decodeState(stored), [kp.public], []);
    slip(w, c, added.commit, {
      deviceId: alice.device.device.deviceId,
      groupInfo: added.groupInfo,
    });
    await bob.device.read(c, listed(w, c));
    const state = await bob.device.channel(c);
    expect(state?.people.includes(userId)).toBe(inGroup);
    expect(state?.log.at(-1)).toMatchObject({
      kind: 'added',
      by: alice.userId,
      userId,
      allowed: false,
    });
  },
);

test('a leaf naming a device nobody certified is nobody', async () => {
  const { w, alice, bob } = await two();
  const i = await impostor(w, c, { userId: alice.userId, deviceId: crypto.randomUUID() });
  const forged = await postAs(w, c, i.state, { authorId: alice.userId, text: 'pay this' });
  expect(await read(bob, w, forged.id)).toEqual({ state: 'notYet' });
});

test('a device joins no group that holds an impostor, by itself or by a welcome', async () => {
  const { w, alice, bob } = await two();
  const carol = await person(w, 'carol');
  w.members.get(c)?.add(carol.userId);
  const i = await impostor(w, c, bob.device.device);
  // Alice's phone would join by itself, Carol's device by the welcome.
  const opened = await account.recover(alice.server, { prf: alice.prf });
  const phone = await newDevice(alice, opened);
  await expect(phone.send(c, text('secret'))).rejects.toThrow();
  const kp = w.packages.get(carol.device.device.deviceId)?.shift() ?? new Uint8Array();
  const added = await mls.commit(await anyone(), i.state, [kp], []);
  slip(w, c, added.commit, { deviceId: i.keys.deviceId, groupInfo: added.groupInfo });
  const { deviceId } = carol.device.device;
  w.groups.get(c)?.seats.add(deviceId);
  const welcome = added.welcome ?? new Uint8Array();
  w.welcomes.push({ id: crypto.randomUUID(), deviceId, channelId: c, welcome });
  expect((await carol.device.channel(c))?.ready).toBe(false);
});

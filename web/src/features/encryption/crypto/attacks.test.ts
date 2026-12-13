// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A server that lies (ADR 0006's threat model): it slips its own device
// into a group, brings in a person nobody added, swaps an identity key,
// hands a welcome of one channel to another, lists a message elsewhere or
// out of order, holds a garbage commit as the next one, and fails after
// storing. The browser must notice each and refuse, never trust its word.
import { unsafeTestingAuthenticationService } from 'ts-mls';

import * as account from './account';
import { uuidV7 } from './bytes';
import { encodePayload } from './payload';
import { certify, revoke } from './trust/identity';
import { Stuck, Untrusted } from './groups/membership';
import * as mls from './mls/mls';
import { MemoryStore } from './store';
import { IdentityMoved, Trust, fingerprint } from './trust/trust';
import { World, enroll, listed, person, text } from './testing';

const a = crypto.randomUUID();
const b = crypto.randomUUID();

/** The server makes a device for userId, certified by identity (a key of
 * its own, or the person's), and joins it into the channel's group by an
 * external commit, past its own rules. */
async function ghost(w: World, channelId: string, userId: string, identitySignKey: Uint8Array) {
  const pair = await (await mls.ciphersuite()).signature.keygen();
  const id = crypto.randomUUID();
  const certificate = await certify(identitySignKey, userId, pair.publicKey);
  w.devices.set(id, { id, userId, signatureKey: pair.publicKey, certificate });
  const g = w.groups.get(channelId);
  if (!g) throw new Error('no group');
  const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
  const made = await mls.joinExternally(ctx, { userId, deviceId: id, ...pair }, g.groupInfo);
  slip(w, channelId, made.commit, { deviceId: id, groupInfo: made.groupInfo });
  g.seats.add(id);
  return { id, state: made.state, keys: { userId, deviceId: id, ...pair } };
}

/** The server lists bytes as the group's next commit, with a GroupInfo
 * (the group's as it was, when none is given). */
function slip(
  w: World,
  channelId: string,
  commit: Uint8Array,
  by: { deviceId?: string; groupInfo?: Uint8Array } = {},
) {
  const g = w.groups.get(channelId);
  if (!g) throw new Error('no group');
  const deviceId = by.deviceId ?? crypto.randomUUID();
  const userId = w.devices.get(deviceId)?.userId ?? crypto.randomUUID();
  const groupInfo = by.groupInfo ?? g.groupInfo;
  g.commits.push({
    epoch: g.epoch,
    deviceId,
    userId,
    commit,
    groupInfo,
    added: [],
    removed: [],
    welcomes: [],
  });
  g.epoch += 1;
  g.groupInfo = groupInfo;
}

/** Alice and Bob in the channels' groups, which Alice made. */
async function two(...channels: string[]) {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  for (const c of channels) {
    w.members.set(c, new Set([alice.userId, bob.userId]));
    await alice.device.send(c, text('opening'));
    await alice.device.invite(c, bob.userId);
  }
  return { w, alice, bob };
}

/** The server serves the person's backup entries in reverse, the oldest
 * last; the person opens it. */
function reversedBackup(w: World, p: Awaited<ReturnType<typeof person>>) {
  const entries = w.entries.get(p.userId) ?? [];
  w.entries.set(p.userId, [...entries].reverse());
  return account.recover(p.server, { prf: p.prf });
}

/** A further device of the person, from the backup they opened, as the
 * engine enrolls it. */
async function newDevice(
  p: Awaited<ReturnType<typeof person>>,
  opened: Awaited<ReturnType<typeof account.recover>>,
) {
  const device = await enroll(p.server, {
    userId: p.userId,
    identitySignKey: opened.identity.signKey,
    backup: opened.backup,
    name: 'phone',
  });
  await device.trust.pinSelf(p.userId, opened.identity.publicKey);
  await device.trust.restore(opened.pins);
  return device;
}

const last = (w: World, channelId: string) => listed(w, channelId).at(-1)?.id ?? '';

test('a device the server slips in without a valid certificate is committed out before anyone writes', async () => {
  const { w, alice } = await two(a);
  const forger = (await mls.ciphersuite()).signature;
  const { id } = await ghost(w, a, alice.userId, (await forger.keygen()).signKey);
  // Every member applies its join alike; Alice, who does not trust it,
  // commits it out and only then writes.
  await alice.device.send(a, text('secret'));
  const g = w.groups.get(a);
  expect(g?.commits.at(-1)?.removed).toEqual([id]);
  expect(g?.seats.has(id)).toBe(false);
  expect(w.messages.at(-1)?.epoch).toBe(g?.epoch);
});

test('a device the roster hides is refused all the same', async () => {
  const { w, alice, bob } = await two(a);
  const { id } = await ghost(w, a, bob.userId, bob.keys.identity.signKey);
  // Certified by Bob's real key (say, a device Bob since lost) yet never
  // shown to Alice: she has no record of it, so it does not get in.
  w.hidden.add(id);
  const before = w.messages.length;
  await expect(alice.device.send(a, text('secret'))).rejects.toThrow(Untrusted);
  expect(w.messages.length).toBe(before);
});

test('a person the server makes a member gets into no group', async () => {
  const { w, alice, bob } = await two(a);
  const mallory = await person(w, 'mallory');
  w.members.get(a)?.add(mallory.userId);
  // Members write on; their devices add nobody new.
  await bob.device.send(a, text('hello'));
  const seats = [...(w.groups.get(a)?.seats ?? [])];
  expect(seats).not.toContain(mallory.device.device.deviceId);
  await expect(mallory.device.send(a, text('let me in'))).rejects.toThrow();
  // The server forces a device of Mallory's in past its own rules: Alice
  // sees it joined without an add and writes nothing while it is there.
  await ghost(w, a, mallory.userId, mallory.keys.identity.signKey);
  const before = w.messages.length;
  await expect(alice.device.send(a, text('secret'))).rejects.toThrow(Untrusted);
  expect(w.messages.length).toBe(before);
  expect((await alice.device.channel(a))?.log.at(-1)).toMatchObject({
    kind: 'joined',
    userId: mallory.userId,
    allowed: false,
  });
});

test('a swapped identity key certifies nothing until the reader accepts it', async () => {
  const { w, alice, bob } = await two(a);
  const swapped = await (await mls.ciphersuite()).signature.keygen();
  const keys = w.keys.get(bob.userId);
  if (!keys) throw new Error('no keys');
  keys.identityKey = swapped.publicKey;
  await ghost(w, a, bob.userId, swapped.signKey);
  await expect(alice.device.send(a, text('secret'))).rejects.toThrow(Untrusted);
  const [warned] = await alice.device.trust.changed();
  expect(warned).toEqual({ userId: bob.userId, fingerprint: await fingerprint(swapped.publicKey) });
  // The server swaps the key once more after Alice was shown the first:
  // her confirmation of what she saw no longer counts.
  const again = await (await mls.ciphersuite()).signature.keygen();
  keys.identityKey = again.publicKey;
  await expect(alice.device.send(a, text('secret'))).rejects.toThrow(Untrusted);
  await expect(alice.device.trust.accept(bob.userId, warned?.fingerprint ?? '')).rejects.toThrow(
    IdentityMoved,
  );
  const [rewarned] = await alice.device.trust.changed();
  expect(rewarned?.fingerprint).toBe(await fingerprint(again.publicKey));
  await alice.device.trust.accept(bob.userId, rewarned?.fingerprint ?? '');
  expect(await alice.device.trust.changed()).toEqual([]);
});

test('a new device starts from the backup’s pins, its own key among them', async () => {
  const { w, alice, bob } = await two(a);
  await bob.device.send(a, text('pinned'));
  await alice.device.read(a, listed(w, a));
  // Before Alice's new device first sees the roster, the server swaps
  // Bob's key and her own.
  const swapped = await (await mls.ciphersuite()).signature.keygen();
  const forBob = w.keys.get(bob.userId);
  const forAlice = w.keys.get(alice.userId);
  const opened = await account.recover(alice.server, { prf: alice.prf });
  if (!forBob || !forAlice) throw new Error('no keys');
  forBob.identityKey = swapped.publicKey;
  forAlice.identityKey = swapped.publicKey;
  const phone = await newDevice(alice, opened);
  await phone.read(a, listed(w, a));
  expect((await phone.trust.changed()).map((c) => c.userId).sort()).toEqual(
    [alice.userId, bob.userId].sort(),
  );
});

test('a welcome handed out for another channel is not taken', async () => {
  const w = new World();
  const alice = await person(w, 'alice');
  const bob = await person(w, 'bob');
  for (const c of [a, b]) {
    w.members.set(c, new Set([alice.userId, bob.userId]));
    await alice.device.send(c, text('opening'));
  }
  await alice.device.invite(a, bob.userId);
  for (const welcome of w.welcomes) welcome.channelId = b;
  await alice.device.invite(b, bob.userId);
  await alice.device.send(b, text('in b'));
  // Bob opens channel B: A's welcome, listed for B, joins A's group, which
  // is dropped; B's own welcome joins B.
  const opened = await bob.device.read(b, listed(w, b));
  expect(opened.get(last(w, b))).toMatchObject({ state: 'open', payload: { text: 'in b' } });
  expect(w.welcomes).toEqual([]);
});

test('the sender is the one the group says, whatever the server lists', async () => {
  const { w, alice, bob } = await two(a);
  await bob.device.send(a, text('from bob'));
  const opened = await alice.device.read(a, listed(w, a));
  expect(opened.get(last(w, a))).toMatchObject({
    state: 'open',
    sender: { userId: bob.userId, deviceId: bob.device.device.deviceId, verified: true },
  });
});

test('a message listed under another id, thread or out of order is unverified', async () => {
  const { w, alice, bob } = await two(a);
  const root = await bob.device.send(a, text('root'));
  await bob.device.send(a, text('one'), { threadRootId: root });
  await bob.device.send(a, text('two'), { threadRootId: root });
  const [first, one, second] = listed(w, a).slice(-3);
  if (!first || !one || !second) throw new Error('not posted');
  // The server lists "one" in no thread, "two" under the root's id, and
  // the replies in the wrong order.
  const lies = [
    { ...second, id: first.id, threadRootId: undefined },
    { ...one, threadRootId: undefined },
  ];
  const opened = await alice.device.read(a, lies);
  expect(opened.get(first.id)).toMatchObject({
    state: 'open',
    misplaced: true,
    sender: { verified: false },
    payload: { text: 'two' },
  });
  expect(opened.get(one.id)).toMatchObject({ misplaced: true, sender: { verified: false } });
  // The message posted under the root's id is still the root, and stays
  // so: what was listed in its place was kept apart.
  const again = await alice.device.read(a, [first, { ...one, id: crypto.randomUUID() }]);
  expect(again.get(first.id)).toMatchObject({ misplaced: true, payload: { text: 'two' } });
  const bobs = await bob.device.read(a, [first]);
  expect(bobs.get(first.id)).toMatchObject({
    payload: { text: 'root' },
    sender: { verified: true },
  });
});

test('a garbage commit, or a message posted as one, between two valid commits is skipped once the members report it', async () => {
  for (const garbage of [
    () => crypto.getRandomValues(new Uint8Array(64)),
    (w: World) => {
      const m = w.messages.at(-1);
      if (!m) throw new Error('no message');
      return m.ciphertext;
    },
  ]) {
    const { w, alice, bob } = await two(a);
    const carol = await person(w, 'carol');
    w.members.get(a)?.add(carol.userId);
    const before = w.groups.get(a)?.epoch;
    slip(w, a, garbage(w));
    // Alice cannot apply it, so none can. Her report alone changes
    // nothing: she waits, her state kept. Bob's makes the quorum.
    await expect(alice.device.invite(a, carol.userId)).rejects.toThrow(Stuck);
    expect(w.groups.get(a)?.skipped).toEqual([]);
    await bob.device.read(a, listed(w, a));
    expect(w.skips).toEqual([
      { channelId: a, epoch: before, by: alice.userId },
      { channelId: a, epoch: before, by: bob.userId },
    ]);
    expect(w.groups.get(a)?.skipped).toMatchObject([{ epoch: before }]);
    // Alice's own commit (Carol's add) is the next from that epoch.
    await alice.device.invite(a, carol.userId);
    await alice.device.send(a, text('after the garbage'));
    for (const reader of [bob.device, carol.device]) {
      const opened = await reader.read(a, listed(w, a));
      expect(opened.get(last(w, a))).toMatchObject({ payload: { text: 'after the garbage' } });
    }
    expect((await bob.device.channel(a))?.skipped).toHaveLength(1);
  }
});

test('a commit stored and then answered with a 500 is taken on the next sync', async () => {
  const { w, alice, bob } = await two(a);
  const carol = await person(w, 'carol');
  w.members.get(a)?.add(carol.userId);
  w.crashAfterCommit = true;
  await expect(alice.device.invite(a, carol.userId)).rejects.toThrow(/500/);
  // The server took the commit: Alice goes on from its epoch, with the
  // secrets it made, and everyone reads her.
  await alice.device.send(a, text('after the crash'));
  for (const reader of [bob.device, carol.device]) {
    const opened = await reader.read(a, listed(w, a));
    expect(opened.get(last(w, a))).toMatchObject({ payload: { text: 'after the crash' } });
  }
});

type Someone = Awaited<ReturnType<typeof person>>;

/** Bob revokes his first device; Alice commits it out. */
async function revokeOld(w: World, alice: Someone, bob: Someone) {
  const old = bob.device.device;
  await bob.server.removeDevice(
    old.deviceId,
    await revoke(bob.keys.identity.signKey, bob.userId, old.publicKey),
  );
  await alice.device.send(a, text('bob’s old device is out'));
  expect([...(w.groups.get(a)?.seats ?? [])]).not.toContain(old.deviceId);
}

test('a KeyPackage handed out under another device’s id is not taken', async () => {
  const { w, alice, bob } = await two(a);
  const old = bob.device.device;
  const oldPackages = [...(w.packages.get(old.deviceId) ?? [])];
  await revokeOld(w, alice, bob);
  const phone = await enroll(bob.server, {
    userId: bob.userId,
    identitySignKey: bob.keys.identity.signKey,
    backup: bob.keys.backup,
    name: 'bob phone',
  });
  // The server answers a claim for Bob's phone with a KeyPackage of his
  // revoked device, which Alice once trusted.
  w.packages.set(phone.device.deviceId, oldPackages);
  w.lastResort.delete(phone.device.deviceId);
  await alice.device.send(a, text('for the phone only'));
  expect([...(w.groups.get(a)?.seats ?? [])]).not.toContain(old.deviceId);
});

test('a revoked device whose revocation the server drops later stays untrusted and is not added again', async () => {
  const { w, alice, bob } = await two(a);
  const old = bob.device.device;
  await revokeOld(w, alice, bob);
  // The server serves the device as Bob's again, its revocation left out.
  const d = w.devices.get(old.deviceId);
  if (!d) throw new Error('no device');
  d.revoked = false;
  delete d.revocation;
  await alice.device.send(a, text('still without it'));
  expect([...(w.groups.get(a)?.seats ?? [])]).not.toContain(old.deviceId);
  const roster = await alice.server.group(a);
  if (!roster) throw new Error('no group');
  expect((await alice.device.trust.of(a, roster)).current.has(old.deviceId)).toBe(false);
});

test('an older pins entry served last rolls no accepted key change back', async () => {
  const { w, alice, bob } = await two(a);
  await alice.device.read(a, listed(w, a));
  // Bob resets his keys; Alice compares the new fingerprint and accepts it.
  const renewed = await (await mls.ciphersuite()).signature.keygen();
  const keys = w.keys.get(bob.userId);
  if (!keys) throw new Error('no keys');
  keys.identityKey = renewed.publicKey;
  await alice.device.read(a, listed(w, a));
  const [changed] = await alice.device.trust.changed();
  await alice.device.trust.accept(bob.userId, changed?.fingerprint ?? '');
  // The server serves Alice's backup with the pins in reverse, the oldest
  // (Bob's old key) last.
  const opened = await reversedBackup(w, alice);
  const fresh = new Trust(new MemoryStore());
  await fresh.restore(opened.pins);
  expect(await fresh.people(alice.userId)).toEqual([
    { userId: bob.userId, fingerprint: await fingerprint(renewed.publicKey), verified: true },
  ]);
});

test('a device slipped in vouches for nobody: its add of another is a stranger too', async () => {
  const { w, alice } = await two(a);
  const mallory = await person(w, 'mallory');
  const eve = await person(w, 'eve');
  w.members.get(a)?.add(mallory.userId);
  w.members.get(a)?.add(eve.userId);
  // The server slips G1 (of Mallory) in, and G1 adds G2 (of Eve).
  const g1 = await ghost(w, a, mallory.userId, mallory.keys.identity.signKey);
  const pair = await (await mls.ciphersuite()).signature.keygen();
  const g2 = crypto.randomUUID();
  const certificate = await certify(eve.keys.identity.signKey, eve.userId, pair.publicKey);
  w.devices.set(g2, { id: g2, userId: eve.userId, signatureKey: pair.publicKey, certificate });
  const [kp] = await mls.keyPackages({ userId: eve.userId, deviceId: g2, ...pair }, 1);
  if (!kp) throw new Error('no KeyPackage');
  const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
  const made = await mls.commit(ctx, g1.state, [kp.public], []);
  slip(w, a, made.commit, { deviceId: g1.id, groupInfo: made.groupInfo });
  w.groups.get(a)?.seats.add(g2);
  // Alice writes nothing while either is there, and neither counts as in.
  await expect(alice.device.send(a, text('secret'))).rejects.toThrow(Untrusted);
  const state = await alice.device.channel(a);
  expect(state?.people).not.toContain(mallory.userId);
  expect(state?.people).not.toContain(eve.userId);
  expect(state?.log.at(-1)).toMatchObject({
    kind: 'added',
    by: mallory.userId,
    userId: eve.userId,
    allowed: false,
  });
});

test('a further device takes the people from its person’s backup, not from a tree with a ghost', async () => {
  const { w, alice } = await two(a);
  const mallory = await person(w, 'mallory');
  w.members.get(a)?.add(mallory.userId);
  await ghost(w, a, mallory.userId, mallory.keys.identity.signKey);
  // Alice's new device joins by itself, into the tree with Mallory's ghost.
  const opened = await account.recover(alice.server, { prf: alice.prf });
  const phone = await newDevice(alice, opened);
  await phone.read(a, listed(w, a));
  const state = await phone.channel(a);
  expect(state?.people).toContain(alice.userId);
  expect(state?.people).not.toContain(mallory.userId);
  await expect(phone.send(a, text('secret'))).rejects.toThrow(Untrusted);
});

test('a device of someone whose people are not backed up waits for a member’s add', async () => {
  const { w, alice } = await two(a);
  // The server serves Alice's new device a backup without the channel's
  // people (it dropped those entries).
  const opened = await account.recover(alice.server, { prf: alice.prf });
  const entries = w.entries.get(alice.userId) ?? [];
  const phone = await enroll(alice.server, {
    userId: alice.userId,
    identitySignKey: opened.identity.signKey,
    backup: opened.backup,
    name: 'alice phone',
  });
  w.entries.set(alice.userId, entries.slice(0, 1));
  await phone.read(a, listed(w, a));
  expect((await phone.channel(a))?.ready).toBe(false);
});

test('a message from a device the server slipped in is unverified', async () => {
  const { w, alice } = await two(a);
  const mallory = await person(w, 'mallory');
  w.members.get(a)?.add(mallory.userId);
  const g1 = await ghost(w, a, mallory.userId, mallory.keys.identity.signKey);
  const id = uuidV7();
  const payload = { v: 2 as const, id, channelId: a, threadRootId: null, seq: 1, ...text('hi') };
  const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
  const sealed = await mls.encrypt(ctx, g1.state, encodePayload(payload));
  const g = w.groups.get(a);
  if (!g) throw new Error('no group');
  w.messages.push({
    id,
    channelId: a,
    authorId: mallory.userId,
    ciphertext: sealed.ciphertext,
    epoch: g.epoch,
  });
  const opened = await alice.device.read(a, listed(w, a));
  expect(opened.get(id)).toMatchObject({
    state: 'open',
    sender: { userId: mallory.userId, verified: false },
  });
});

test('a person who left is not known to a further device, whatever backup entry comes last', async () => {
  const { w, alice } = await two(a);
  const carol = await person(w, 'carol');
  w.members.get(a)?.add(carol.userId);
  await alice.device.invite(a, carol.userId);
  // Carol leaves; Alice's device drops her and commits her out.
  w.members.get(a)?.delete(carol.userId);
  await alice.device.send(a, text('after carol'));
  // The server serves Alice's backup with the entries reversed: the older
  // people record, with Carol in, last.
  const opened = await reversedBackup(w, alice);
  const phone = await newDevice(alice, opened);
  // The server lists Carol as a member again to the new device.
  w.members.get(a)?.add(carol.userId);
  await phone.read(a, listed(w, a));
  const state = await phone.channel(a);
  expect(state?.people).toContain(alice.userId);
  expect(state?.people).not.toContain(carol.userId);
});

test('a device without the group’s state counts a revocation from the epoch it reached, not the one the server claims', async () => {
  const { w, alice, bob } = await two(a);
  await alice.device.read(a, listed(w, a));
  const reached = w.groups.get(a)?.epoch ?? 0;
  const old = bob.device.device;
  // Alice's device lost the group's state (it was removed, or its store
  // was cleared); Bob revokes his device, and the server claims an epoch
  // far ahead.
  await alice.store.delete(`group:${a}`);
  await bob.server.removeDevice(
    old.deviceId,
    await revoke(bob.keys.identity.signKey, bob.userId, old.publicKey),
  );
  const honest = alice.server.group.bind(alice.server);
  const claimed = async (channelId: string) => {
    const roster = await honest(channelId);
    return roster && { ...roster, epoch: 1_000_000 };
  };
  alice.server.group = claimed;
  await alice.device.read(a, listed(w, a)).catch(() => undefined);
  const roster = await claimed(a);
  if (!roster) throw new Error('no group');
  const trust = await alice.device.trust.of(a, roster, 0);
  expect(trust.validAt(old.deviceId, bob.userId, reached)).toBe(true);
  expect(trust.validAt(old.deviceId, bob.userId, reached + 1)).toBe(false);
  expect(trust.validAt(old.deviceId, bob.userId, 999_999)).toBe(false);
});

test.each([
  ['the roster lists', false],
  ['the roster says not in the group, though the tree holds,', true],
])(
  'a further device added by a ghost’s welcome waits for its person’s people when %s their other device',
  async (_, hide) => {
    const { w, alice } = await two(a);
    const mallory = await person(w, 'mallory');
    w.members.get(a)?.add(mallory.userId);
    const slipped = await ghost(w, a, mallory.userId, mallory.keys.identity.signKey);
    // Alice's new device, whose backup lacks the channel's people (the
    // server dropped them), is added by the ghost, into a tree with it.
    const opened = await account.recover(alice.server, { prf: alice.prf });
    const entries = w.entries.get(alice.userId) ?? [];
    const phone = await newDevice(alice, opened);
    w.entries.set(alice.userId, entries.slice(0, 1));
    const keyPackage = w.packages.get(phone.device.deviceId)?.shift();
    const g = w.groups.get(a);
    if (!keyPackage || !g) throw new Error('no KeyPackage or group');
    const ctx = await mls.contextOf(unsafeTestingAuthenticationService);
    const added = await mls.commit(ctx, slipped.state, [keyPackage], []);
    slip(w, a, added.commit, { deviceId: slipped.id, groupInfo: added.groupInfo });
    g.seats.add(phone.device.deviceId);
    if (hide) g.seats.delete(alice.device.device.deviceId);
    w.welcomes.push({
      id: crypto.randomUUID(),
      deviceId: phone.device.deviceId,
      channelId: a,
      welcome: added.welcome ?? new Uint8Array(),
    });
    await phone.read(a, listed(w, a));
    const state = await phone.channel(a);
    expect(state?.ready).toBe(false);
    expect(state?.people ?? []).not.toContain(mallory.userId);
    // The welcome waits for the people to come with the backup.
    expect(w.welcomes.filter((x) => x.deviceId === phone.device.deviceId)).toHaveLength(1);
  },
);

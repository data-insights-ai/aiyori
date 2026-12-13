// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A channel never stays stuck (ADR 0006): a member who alone cannot apply
// a commit joins again; one most members cannot apply is skipped, never on
// one member's word nor a removal, and those who had applied it join
// again; a member who posts garbage again and again is stopped; and when
// the group cannot go on, a member starts the channel's next one, whose
// members still open the old group's messages.
import type { Client } from './client';
import { Stuck } from './groups/groupErrors';
import { Conflict, Refused } from './server';
import { revoke } from './trust/identity';
import { World, enroll, listed, person, text } from './testing';

const ch = crypto.randomUUID();

/** Alice, Bob and Carol in the channel's group, which Alice made. */
async function three() {
  const w = new World();
  const [alice, bob, carol] = await Promise.all(
    ['alice', 'bob', 'carol'].map((name) => person(w, name)),
  );
  if (!alice || !bob || !carol) throw new Error('no people');
  w.members.set(ch, new Set([alice.userId, bob.userId, carol.userId]));
  await alice.device.send(ch, text('opening'));
  await alice.device.invite(ch, bob.userId);
  await alice.device.invite(ch, carol.userId);
  for (const p of [bob, carol]) await p.device.read(ch, listed(w, ch));
  return { w, alice, bob, carol };
}

/** Three in the group, and Alice adds Dave. */
async function aliceAddsDave() {
  const t = await three();
  const dave = await person(t.w, 'dave');
  t.w.members.get(ch)?.add(dave.userId);
  await t.alice.device.invite(ch, dave.userId);
  return { ...t, dave };
}

/** Three in the group, and Bob's commit adding Dave, made from epoch at. */
async function bobAddsDave() {
  const { w, alice, bob, carol } = await three();
  const dave = await person(w, 'dave');
  w.members.get(ch)?.add(dave.userId);
  await bob.device.invite(ch, dave.userId);
  return { w, alice, bob, carol, dave, at: (w.groups.get(ch)?.epoch ?? 0) - 1 };
}

const last = (w: World) => listed(w, ch).at(-1)?.id ?? '';

/** Each reader opens the channel's last message, with its text. */
async function allRead(w: World, readers: Client[], said: string) {
  for (const reader of readers) {
    const opened = await reader.read(ch, listed(w, ch));
    expect(opened.get(last(w))).toMatchObject({ state: 'open', payload: { text: said } });
  }
}

/** The server hands a person the commit made from epoch garbled, as a
 * committer who encrypted their path secret as garbage would. */
function garbled(p: Awaited<ReturnType<typeof person>>, epoch: number) {
  const commits = p.server.commits.bind(p.server);
  p.server.commits = async (channelId, since) =>
    (await commits(channelId, since)).map((c) =>
      c.epoch === epoch ? { ...c, commit: c.commit.map((x, i) => (i > 40 ? x ^ 1 : x)) } : c,
    );
  return () => {
    p.server.commits = commits;
  };
}

test('a member who alone cannot apply a commit joins again, and the group keeps the commit', async () => {
  const { w, alice, bob, carol, dave, at } = await bobAddsDave();
  await alice.device.read(ch, listed(w, ch));
  const restore = garbled(carol, at);
  // Carol's report alone skips nothing; she joins again from the
  // server's GroupInfo, replacing her leaf.
  await carol.device.read(ch, listed(w, ch));
  restore();
  expect(w.groups.get(ch)?.skipped).toEqual([]);
  expect(w.groups.get(ch)?.epoch).toBe(at + 2);
  // Dave came in by the commit Carol could not apply: she sees him
  // waiting, and writes once she adds him herself.
  expect((await carol.device.channel(ch))?.waiting).toEqual([dave.userId]);
  await carol.device.invite(ch, dave.userId);
  await carol.device.send(ch, text('from carol'));
  await allRead(w, [alice.device, bob.device, dave.device], 'from carol');
});

test('a commit no member can apply is skipped once most report it, and its poster joins again', async () => {
  // Bob adds Dave, but posts the GroupInfo of the epoch before: no member
  // can apply the commit, nor join from it; only Bob holds its state.
  const { w, alice, bob, carol, dave } = await bobAddsDave();
  const g = w.groups.get(ch);
  const [before, made] = g?.commits.slice(-2) ?? [];
  if (!g || !before || !made) throw new Error('no commits');
  made.groupInfo = before.groupInfo;
  g.groupInfo = before.groupInfo;
  // Alice's report alone skips nothing; Carol's, the second of three
  // others, does.
  await alice.device.read(ch, listed(w, ch));
  expect(g.skipped).toEqual([]);
  await carol.device.read(ch, listed(w, ch));
  expect(g.epoch).toBe(made.epoch);
  expect(g.skipped).toMatchObject([{ epoch: made.epoch, userId: bob.userId }]);
  // Bob finds his state off the server's chain and joins again, adding
  // Dave anew; everyone reads on.
  await bob.device.send(ch, text('from bob'));
  await allRead(w, [alice.device, carol.device, dave.device], 'from bob');
});

test('one member’s report of a valid commit changes nothing, and a removal is never skipped', async () => {
  const { w, alice, bob, carol, dave } = await aliceAddsDave();
  await dave.device.read(ch, listed(w, ch));
  const report = (p: typeof alice, epoch: number) =>
    p.server.skipCommit(ch, epoch, p.device.device.deviceId);
  const added = (w.groups.get(ch)?.epoch ?? 0) - 1;
  expect(await report(bob, added)).toBe(added + 1);
  expect(w.groups.get(ch)?.skipped).toEqual([]);
  // Carol leaves; Bob commits her device out. However many report it,
  // the removal stands.
  w.members.get(ch)?.delete(carol.userId);
  await bob.device.send(ch, text('without carol'));
  const removal = (w.groups.get(ch)?.epoch ?? 0) - 1;
  await expect(report(alice, removal)).rejects.toThrow(Refused);
  await expect(report(dave, removal)).rejects.toThrow(Refused);
  expect(w.groups.get(ch)?.epoch).toBe(removal + 1);
  expect(w.groups.get(ch)?.seats.has(carol.device.device.deviceId)).toBe(false);
});

/** The server sets the group back before its first removal, the removed
 * devices seated again; the group and the commit it took out. */
function setBack(w: World) {
  const g = w.groups.get(ch);
  const removal = g?.commits.findIndex((c) => c.removed.length > 0) ?? -1;
  const [taken] = g?.commits.slice(removal) ?? [];
  if (!g || !taken) throw new Error('no removal');
  g.commits.splice(removal);
  g.epoch = taken.epoch;
  g.groupInfo = g.commits.at(-1)?.groupInfo ?? g.initial;
  for (const id of taken.removed) g.seats.add(id);
  return { g, taken };
}

/** Three in the group; Bob leaves, Carol commits his device out, and
 * Alice follows. */
async function bobLeft() {
  const t = await three();
  t.w.members.get(ch)?.delete(t.bob.userId);
  await t.carol.device.send(ch, text('without bob'));
  await t.alice.device.read(ch, listed(t.w, ch));
  return t;
}

test('a server that moves the group back past a removal gets no member to join it again', async () => {
  const { w, alice, bob, carol } = await three();
  // Carol leaves; Alice commits her device out, Bob follows.
  w.members.get(ch)?.delete(carol.userId);
  await alice.device.send(ch, text('without carol'));
  await bob.device.read(ch, listed(w, ch));
  // The server sets the group back before the removal, Carol a member
  // again: Alice and Bob would join a tree that holds her device.
  const { g, taken } = setBack(w);
  w.members.get(ch)?.add(carol.userId);
  for (const p of [alice, bob])
    await expect(p.device.send(ch, text('to carol?'))).rejects.toThrow(Stuck);
  expect([...g.seats].filter((id) => taken.removed.includes(id))).toEqual(taken.removed);
  expect(g.epoch).toBe(taken.epoch);
});

test('a member added back joins a tree that holds a device added back before her', async () => {
  const { w, alice, bob, carol } = await bobLeft();
  // Alice leaves; then Bob and Alice are added back, in that order.
  w.members.get(ch)?.delete(alice.userId);
  await carol.device.send(ch, text('without alice'));
  w.members.get(ch)?.add(bob.userId);
  await carol.device.invite(ch, bob.userId);
  w.members.get(ch)?.add(alice.userId);
  await carol.device.invite(ch, alice.userId);
  // Her welcome's tree, of a later epoch, holds Bob's device again.
  await carol.device.send(ch, text('welcome back'));
  await allRead(w, [alice.device, bob.device], 'welcome back');
  // Carol, whom Alice trusts, made the welcome: she vouches for Bob, whom
  // Alice writes to as to anyone in.
  await alice.device.send(ch, text('from alice'));
  expect(w.groups.get(ch)?.seats.has(bob.device.device.deviceId)).toBe(true);
  await allRead(w, [bob.device, carol.device], 'from alice');
});

test.each([
  ['whose person left the channel', false],
  ['revoked', true],
])(
  'a device %s that welcomes a member into a fork from before its removal reads nothing she writes',
  async (_, revoked) => {
    const { w, alice, bob, carol, dave } = await aliceAddsDave();
    await alice.device.send(ch, text('with dave'));
    await allRead(w, [bob.device, carol.device, dave.device], 'with dave');
    const d = dave.device.device;
    // Dave's device goes: revoked, or with Dave leaving the channel. Alice
    // sees it go, then leaves and sees her own removal.
    if (revoked)
      await dave.server.removeDevice(
        d.deviceId,
        await revoke(dave.keys.identity.signKey, dave.userId, d.publicKey),
      );
    else w.members.get(ch)?.delete(dave.userId);
    await carol.device.send(ch, text('without dave'));
    await alice.device.read(ch, listed(w, ch));
    w.members.get(ch)?.delete(alice.userId);
    await carol.device.send(ch, text('without alice'));
    await alice.device.read(ch, listed(w, ch));
    // The server forks the group from before Dave's removal, Dave a member
    // again and his device not revoked. Alice's new phone joins it by the
    // welcome Dave's device makes.
    setBack(w);
    const served = w.devices.get(d.deviceId);
    if (served) {
      served.revoked = false;
      delete served.revocation;
    }
    for (const p of [dave, alice]) w.members.get(ch)?.add(p.userId);
    const phone = await enroll(alice.server, {
      userId: alice.userId,
      identitySignKey: alice.keys.identity.signKey,
      backup: alice.keys.backup,
      name: 'alice phone',
    });
    await phone.trust.pinSelf(alice.userId, alice.keys.identity.publicKey);
    await dave.device.send(ch, text('in the fork'));
    // The phone writes only once Dave's device is out, or not at all.
    const wrote = await phone.send(ch, text('for the members')).then(
      () => true,
      () => false,
    );
    if (wrote) expect(w.groups.get(ch)?.seats.has(d.deviceId)).toBe(false);
    const opened = await dave.device.read(ch, listed(w, ch));
    expect(opened.get(last(w))).not.toMatchObject({ payload: { text: 'for the members' } });
  },
);

test.each([
  ['', false],
  [', also after a roster that dropped her', true],
])(
  'a fork from before a removal, numbered past it, gets no member who saw the removal%s',
  async (_, dropped) => {
    const { w, alice, bob } = await bobLeft();
    const [dave, erin] = await Promise.all([person(w, 'dave'), person(w, 'erin')]);
    if (dropped) {
      // The server's roster says Alice is out; her state says she is in.
      const group = alice.server.group.bind(alice.server);
      alice.server.group = async (c) => {
        const roster = await group(c);
        return (
          roster && { ...roster, members: roster.members.filter((m) => m.userId !== alice.userId) }
        );
      };
      await alice.device.read(ch, listed(w, ch));
      alice.server.group = group;
    }
    // The server forks the group from before the removal and lets Bob, who
    // never saw it, commit on: the fork's epochs pass the removal's.
    const { g, taken } = setBack(w);
    const removedAt = taken.epoch + 1;
    for (const p of [bob, dave, erin]) w.members.get(ch)?.add(p.userId);
    await bob.device.invite(ch, dave.userId);
    await bob.device.invite(ch, erin.userId);
    expect(g.epoch).toBeGreaterThan(removedAt);
    await expect(alice.device.send(ch, text('to the fork?'))).rejects.toThrow(Stuck);
  },
);

test('a device added back by a commit this device applied is in the trees it joins later', async () => {
  const { w, alice, bob, carol } = await bobLeft();
  w.members.get(ch)?.add(bob.userId);
  await carol.device.invite(ch, bob.userId);
  await alice.device.read(ch, listed(w, ch));
  // Alice's state is lost; she joins again by herself, Bob in the tree.
  await alice.store.delete(`group:${ch}`);
  await alice.device.send(ch, text('after joining again'));
  await allRead(w, [bob.device, carol.device], 'after joining again');
});

test('a member who posts garbage again and again is stopped, and the channel goes on', async () => {
  const { w, alice, bob, carol } = await three();
  const garbage = async () => {
    const g = w.groups.get(ch);
    if (!g) throw new Error('no group');
    return carol.server.postCommit(ch, {
      deviceId: carol.device.device.deviceId,
      epoch: g.epoch,
      commit: crypto.getRandomValues(new Uint8Array(64)),
      groupInfo: g.groupInfo,
      added: [],
      removed: [],
      external: false,
    });
  };
  for (let i = 0; i < 5; i++) {
    await garbage();
    // Bob's report, then Alice's, skip it.
    await bob.device.read(ch, listed(w, ch));
    await alice.device.send(ch, text(`message ${String(i)}`));
    await allRead(w, [bob.device], `message ${String(i)}`);
  }
  expect(w.groups.get(ch)?.skipped).toHaveLength(5);
  expect(w.groups.get(ch)?.skipped.every((s) => s.userId === carol.userId)).toBe(true);
  await expect(garbage()).rejects.toThrow(Refused);
  await bob.device.send(ch, text('still here'));
  await allRead(w, [alice.device], 'still here');
});

test('a member starts the channel’s next group once a reported commit stands; the others join it and still open the old messages', async () => {
  const { w, alice, bob, carol, at } = await bobAddsDave();
  // Bob writes after adding Dave; Alice and Carol are still an epoch
  // behind when Alice resets.
  await bob.device.send(ch, text('before the reset'));
  const before = last(w);
  await expect(alice.device.restart(ch)).rejects.toThrow(Conflict);
  // Alice's browser could not apply Bob's commit: her report stands.
  await alice.server.skipCommit(ch, at, alice.device.device.deviceId);
  await alice.device.restart(ch);
  expect(w.groups.get(ch)).toMatchObject({ generation: 1, started: { by: alice.userId } });
  await alice.device.send(ch, text('after the reset'));
  // The old group's commits stay: those behind follow them to open its
  // messages.
  for (const p of [bob, carol, alice]) {
    const opened = await p.device.read(ch, listed(w, ch));
    expect(opened.get(before)).toMatchObject({
      state: 'open',
      payload: { text: 'before the reset' },
    });
    expect((await p.device.channel(ch))?.started?.by).toBe(alice.userId);
  }
  for (const p of [bob, carol]) {
    const opened = await p.device.read(ch, listed(w, ch));
    expect(opened.get(last(w))).toMatchObject({
      state: 'open',
      payload: { text: 'after the reset' },
    });
  }
  await carol.device.send(ch, text('in the new group'));
  await allRead(w, [alice.device, bob.device], 'in the new group');
});

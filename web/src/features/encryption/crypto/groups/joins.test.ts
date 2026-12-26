// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Devices that joined by themselves while a reader was away: what ended
// their trust since (a revocation, a changed identity key, their owner's
// leave) does not make the join a breach in the reader's log.
import * as account from '../account';
import { listed, text } from '../testing';
import { newDevice, two } from '../testing/devices';
import { anyone, slip } from '../testing/impostor';
import * as mls from '../mls';
import { revoke } from '../trust/identity';

const channel = crypto.randomUUID();

/** Alice and Bob in the channel's group; Bob's phone then joins by itself
 * and writes, while Alice is away. */
async function phoneJoined() {
  const { w, alice, bob } = await two(channel);
  await bob.device.read(channel, listed(w, channel));
  const phone = await newDevice(bob, await account.recover(bob.server, { prf: bob.prf }));
  await phone.send(channel, text('from the phone'));
  const g = w.groups.get(channel);
  expect([...(g?.seats ?? [])]).toContain(phone.device.deviceId);
  const flagged = async () =>
    (await alice.device.channel(channel))?.log.filter((c) => !c.allowed) ?? [];
  return { w, alice, bob, phone: phone.device, flagged };
}

/** Bob revokes his phone, and his first device commits it out. */
async function revokePhone({ bob, phone }: Awaited<ReturnType<typeof phoneJoined>>) {
  await bob.server.removeDevice(
    phone.deviceId,
    await revoke(bob.keys.identity.signKey, bob.userId, phone.publicKey),
  );
  await bob.device.send(channel, text('without the phone'));
}

/** Alice's sync reads who is in the channel and what was revoked, then
 * goes offline before the commits she missed: the first call only checks
 * the state she has. */
async function syncFails({ alice }: Awaited<ReturnType<typeof phoneJoined>>) {
  const commits = alice.server.commits.bind(alice.server);
  vi.spyOn(alice.server, 'commits')
    .mockImplementationOnce(commits)
    .mockRejectedValueOnce(new Error('offline'));
  await expect(alice.device.send(channel, text('lost'))).rejects.toThrow('offline');
}

/** Whatever joins as Bob's phone after he left is flagged, and goes again. */
async function expectFlaggedAgain(s: Awaited<ReturnType<typeof phoneJoined>>) {
  const g = s.w.groups.get(channel);
  if (!g) throw new Error('no group');
  const made = await mls.joinExternally(await anyone(), s.phone, g.groupInfo);
  slip(s.w, channel, made.commit, { deviceId: s.phone.deviceId, groupInfo: made.groupInfo });
  g.seats.add(s.phone.deviceId);
  await s.alice.device.send(channel, text('still without Bob'));
  expect(await s.flagged()).toMatchObject([{ kind: 'joined', deviceId: s.phone.deviceId }]);
  expect([...g.seats]).toEqual([s.alice.device.device.deviceId]);
}

test('a device revoked after it joined is not flagged for who was away', async () => {
  const s = await phoneJoined();
  await revokePhone(s);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.flagged()).toEqual([]);
  expect([...(s.w.groups.get(channel)?.seats ?? [])]).not.toContain(s.phone.deviceId);
});

test('nor when the reader learned of the revocation in a sync that failed before the join', async () => {
  const s = await phoneJoined();
  await revokePhone(s);
  await syncFails(s);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.flagged()).toEqual([]);
});

test('a device whose owner’s identity key changed after it joined is not flagged', async () => {
  const s = await phoneJoined();
  const keys = s.w.keys.get(s.bob.userId);
  if (!keys) throw new Error('no keys');
  keys.identityKey = (await (await mls.ciphersuite()).signature.keygen()).publicKey;
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.alice.device.trust.changed()).toHaveLength(1);
  expect(await s.flagged()).toEqual([]);
});

test('a device whose owner left after it joined is not flagged, also after a failed sync', async () => {
  const s = await phoneJoined();
  s.w.members.get(channel)?.delete(s.bob.userId);
  await syncFails(s);
  await s.alice.device.send(channel, text('without Bob'));
  expect(await s.flagged()).toEqual([]);
  const g = s.w.groups.get(channel);
  if (!g) throw new Error('no group');
  expect([...g.seats]).toEqual([s.alice.device.device.deviceId]);

  await expectFlaggedAgain(s);
});

test('one false epoch of the server does not hide later joins of who left', async () => {
  const s = await phoneJoined();
  s.w.members.get(channel)?.delete(s.bob.userId);
  const group = await s.alice.server.group(channel);
  if (!group) throw new Error('no group');
  const lie = vi.spyOn(s.alice.server, 'group');
  lie.mockResolvedValue({ ...group, epoch: 1_000_000 });
  await syncFails(s);
  lie.mockRestore();
  await s.alice.device.send(channel, text('without Bob'));
  await expectFlaggedAgain(s);
});

test('a leave counts from the last one: a join between two is not flagged', async () => {
  const s = await phoneJoined();
  const members = s.w.members.get(channel);
  members?.delete(s.bob.userId);
  await s.alice.device.send(channel, text('without Bob'));
  members?.add(s.bob.userId);
  await s.alice.device.invite(channel, s.bob.userId);
  // A further phone of Bob's joins while Alice is away; then he leaves again.
  await s.bob.device.read(channel, listed(s.w, channel));
  const next = await newDevice(s.bob, await account.recover(s.bob.server, { prf: s.bob.prf }));
  await next.send(channel, text('from the next phone'));
  members?.delete(s.bob.userId);
  await s.alice.device.send(channel, text('without Bob again'));
  expect(await s.flagged()).toEqual([]);
});

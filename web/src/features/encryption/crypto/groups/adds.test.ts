// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Members added and removed while a reader was away: what happened since to
// who added them, or that they came back, makes the change no breach in the
// reader's log.
import { listed, person, text } from '../testing';
import { changeIdentity, syncFails, two } from '../testing/devices';
import { Untrusted } from './groupErrors';

const channel = crypto.randomUUID();

/** Alice and Bob in the channel's group; Bob adds Carol, Alice away. */
async function carolAdded() {
  const { w, alice, bob } = await two(channel);
  const carol = await person(w, 'carol');
  w.members.get(channel)?.add(carol.userId);
  await bob.device.read(channel, listed(w, channel));
  await bob.device.invite(channel, carol.userId);
  const log = async () => (await alice.device.channel(channel))?.log ?? [];
  return { w, alice, bob, carol, log };
}

test('an add is not flagged because who made it left since', async () => {
  const s = await carolAdded();
  s.w.members.get(channel)?.delete(s.bob.userId);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.log()).toContainEqual(
    expect.objectContaining({ kind: 'added', userId: s.carol.userId, allowed: true }),
  );
  expect((await s.log()).filter((c) => !c.allowed)).toEqual([]);
  // When Bob left is the server's word, so Alice writes only once a member
  // she trusts added Carol: she herself.
  await expect(s.alice.device.send(channel, text('after'))).rejects.toThrow(Untrusted);
  await s.alice.device.invite(channel, s.carol.userId);
  await s.alice.device.send(channel, text('with Carol'));
  const seats = [s.alice, s.carol].map((p) => p.device.device.deviceId);
  expect(s.w.groups.get(channel)?.seats).toEqual(new Set(seats));
});

test('nor because their identity key changed since', async () => {
  const s = await carolAdded();
  await changeIdentity(s.w, s.bob);
  await s.alice.device.read(channel, listed(s.w, channel));
  expect(await s.alice.device.trust.changed()).toHaveLength(1);
  expect((await s.log()).filter((c) => !c.allowed)).toEqual([]);
});

test('a removal is not flagged because the person came back since', async () => {
  const { w, alice, bob } = await two(channel);
  const carol = await person(w, 'carol');
  const members = w.members.get(channel);
  members?.add(carol.userId);
  await alice.device.invite(channel, carol.userId);
  await carol.device.read(channel, listed(w, channel));
  members?.delete(bob.userId);
  // Alice learns that Bob left, then goes offline before Carol's commit
  // that takes him out.
  await carol.device.send(channel, text('without Bob'));
  await syncFails(alice, channel);
  members?.add(bob.userId);
  await carol.device.invite(channel, bob.userId);
  await alice.device.read(channel, listed(w, channel));
  const log = (await alice.device.channel(channel))?.log ?? [];
  expect(log).toContainEqual(expect.objectContaining({ kind: 'removed', userId: bob.userId }));
  expect(log.filter((c) => !c.allowed)).toEqual([]);
});

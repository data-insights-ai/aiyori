// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Carol writes, and leaves the channel: what she wrote as a member stays, on
// every device, whether it reads her edit before or after the group moved on.
import { listed, text } from '../../encryption/crypto/testing';
import type { SealedDocument } from './document';
import { Channel, type Person, reads, type } from './testing';

/** Alice, Bob and Carol with the document open; Carol's edit is only on the
 * server, and she is no member any more. */
async function left(later: string[] = [], before?: (all: Setting) => Promise<void>) {
  const { channel, people } = await Channel.with(['alice', 'bob', 'carol'], later);
  const [alice, bob, carol, dora] = people as [Person, Person, Person, Person];
  const devices = [];
  for (const p of [alice, bob, carol]) {
    const d = channel.on(p);
    await d.load();
    devices.push(d);
  }
  const [a, b, c] = devices as [SealedDocument, SealedDocument, SealedDocument];
  const setting = { channel, alice, bob, carol, dora, a, b, c };
  await before?.(setting);
  await type(c, ' hers').catch(() => type(c, ' hers'));
  channel.world.members.get(channel.channelId)?.delete(carol.userId);
  return setting;
}
type Setting = {
  channel: Channel;
  alice: Person;
  bob: Person;
  carol: Person;
  dora: Person;
  a: SealedDocument;
  b: SealedDocument;
  c: SealedDocument;
};

const epochOf = ({ world, channelId }: Channel) => world.groups.get(channelId)?.epoch;

/** Each has Carol's words, nobody was asked to choose, and all write on. */
async function kept(words: string, ...devices: SealedDocument[]) {
  for (const d of [...devices, ...devices]) await d.heard(true);
  for (const d of devices) {
    expect(d.shown()).toMatchObject({ phase: 'following' });
    expect(d.shown().contest).toBeUndefined();
    expect(reads(d)).toEqual(['Plan', words]);
  }
  for (const [i, d] of devices.entries()) {
    const more = ` ${String(i)}`;
    await type(d, more).catch(() => type(d, more));
    words += more;
    for (const other of devices) await other.heard();
  }
  for (const d of devices) expect(reads(d)).toEqual(['Plan', words]);
}

test('devices that read her edit before the group moves on keep it', async () => {
  const { channel, a, b } = await left();
  const epoch = epochOf(channel);
  await a.heard();
  await b.heard();
  expect(epochOf(channel)).toBe(epoch);
  expect(channel.listed.entries).toHaveLength(2);
  await kept('one hers', a, b);
});

test('also where a device opened messages of that epoch first', async () => {
  const { channel, alice, a, b } = await left([], async ({ channel: on, carol }) => {
    await carol.device.send(on.channelId, text('bye'));
  });
  const messages = await alice.device.read(
    channel.channelId,
    listed(channel.world, channel.channelId),
  );
  expect([...messages.values()].at(-1)).toMatchObject({
    state: 'open',
    sender: { verified: true },
  });
  await kept('one hers', a, b);
});

test('the only device that remains keeps it', async () => {
  const { channel, bob, a } = await left();
  channel.world.members.get(channel.channelId)?.delete(bob.userId);
  await kept('one hers', a);
});

test('a device that reads it after the group moved on keeps it', async () => {
  const { channel, a, b } = await left();
  const epoch = epochOf(channel) ?? 0;
  await a.heard();
  await type(a, ' his').catch(() => type(a, ' his'));
  expect(epochOf(channel)).toBeGreaterThan(epoch);
  await kept('one hers his', b, a);
});

test('a device that was away while the group moved on before her edit keeps it', async () => {
  const { a, b } = await left(['dora'], async ({ channel, bob, dora }) => {
    await bob.device.invite(channel.channelId, dora.userId);
  });
  await a.heard();
  expect(reads(a)).toEqual(['Plan', 'one hers']);
  await kept('one hers', a, b);
});

test('what another wrote on top of it stays with it', async () => {
  const { channel, bob, carol, a, b } = await left([], async ({ b: other, c }) => {
    await type(c, ' first');
    await other.heard();
    await type(other, ' his');
    await c.heard();
  });
  expect(channel.listed.entries.map((e) => e.by)).toEqual([
    expect.any(String),
    carol.userId,
    bob.userId,
    carol.userId,
  ]);
  await kept('one first his hers', a, b);
});

test('it stays also where the channel starts its next group before anyone read it', async () => {
  const { channel, alice, a, b } = await left();
  const at = (epochOf(channel) ?? 0) - 1;
  await alice.server.skipCommit(channel.channelId, at, alice.device.device.deviceId);
  await alice.device.restart(channel.channelId);
  await kept('one hers', a, b);
});

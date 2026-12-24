// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An entry of a member whose devices nobody trusts any more, as their
// identity key changed: each device stops at it until the person says so,
// and no document ends there, whatever the member seals.
import type { SealedDocument } from './document';
import { writeEdit, writeText } from './text';
import { Channel, type Person, reads, said, type } from './testing';

/** Alice and Bob with the document open, and Carol, no device trusts, whose
 * entry comes next. */
async function stopped(kind: 'commit' | 'snapshot') {
  const { channel, people } = await Channel.with(['alice', 'bob', 'carol']);
  const [alice, bob, carol] = people as [Person, Person, Person];
  channel.distrusted.add(carol.userId);
  const a = channel.on(alice);
  const b = channel.on(bob);
  await a.load();
  await b.load();
  const held = a.shown().stood?.held;
  const plain =
    kind === 'commit'
      ? writeEdit({ base: held?.base ?? '', steps: [], title: 'Hers' })
      : writeText(said('Hers', 'hers'));
  await channel.put(carol, kind, plain, { version: 1, previous: held?.hash ?? '' });
  for (const d of [a, b]) {
    await d.heard();
    expect(d.shown().stop?.why).toBe('sender');
  }
  expect(channel.listed.entries).toHaveLength(2);
  return { channel, carol, a, b };
}

/** Both have the text from before Carol's entry, and write on. */
async function goOn(...devices: SealedDocument[]) {
  for (const d of [...devices, ...devices]) await d.heard();
  for (const d of devices) {
    expect(d.shown().phase).toBe('following');
    expect(reads(d)).toEqual(['Plan', 'one']);
  }
  const [first] = devices;
  if (first) await type(first, ' and on');
  for (const d of devices) {
    await d.heard();
    expect(reads(d)).toEqual(['Plan', 'one and on']);
  }
}

test('once that person left the channel, the devices go on after it by themselves', async () => {
  const { channel, carol, a, b } = await stopped('commit');
  channel.world.members.get(channel.channelId)?.delete(carol.userId);
  await a.heard(true);
  await goOn(b, a);
});

test('while they are a member, one who starts anew brings everyone past it', async () => {
  const { a, b } = await stopped('commit');
  await a.startAnew();
  await goOn(a, b);
});

test('a snapshot of theirs leaves who starts anew the text it had, to choose', async () => {
  const { a, b } = await stopped('snapshot');
  await a.startAnew();
  expect(reads(a)).toEqual(['Plan', 'one']);
  const own = a.shown().contest?.options.find((o) => o.text?.doc.textContent === 'one');
  // Hers is listed, and nobody can choose it.
  expect(a.shown().contest?.options.filter((o) => o.text)).toEqual([own]);
  await a.settle(own?.hash ?? '');
  await goOn(a, b);
});

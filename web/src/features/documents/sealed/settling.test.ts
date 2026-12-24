// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a sealed document whose texts differ comes back to one text on every
// member's device: a snapshot with a wrong text, an objection that comes
// late, a split, and the group's epoch changing before anyone chose.
import type { Shown } from './follower';
import type { SealedDocument } from './document';
import { writeText } from './text';
import { Channel, type Listed, type Person, reads, said, type } from './testing';

const optionSaying = (shown: Shown, words: string) => {
  const o = shown.contest?.options.find((x) => x.text?.doc.textContent === words);
  if (!o) throw new Error(`nobody sealed "${words}"`);
  return o.hash;
};

const all = async (...devices: SealedDocument[]) => {
  for (const d of devices) await d.heard();
};

/** Alice, Bob and Carol with the document open. */
async function three(later: string[] = []) {
  const { channel, people } = await Channel.with(['alice', 'bob', 'carol'], later);
  const devices = [];
  for (const p of people.slice(0, 3)) {
    const d = channel.on(p);
    await d.load();
    devices.push(d);
  }
  const [a, b, c] = devices as [SealedDocument, SealedDocument, SealedDocument];
  const [alice, bob, carol, dora] = people as [Person, Person, Person, Person];
  return { channel, alice, bob, carol, dora, a, b, c };
}

/** Mallory's device seals a snapshot that leaves something out. */
async function wrongSnapshot(channel: Channel, by: Person, honest: SealedDocument, words: string) {
  const held = honest.shown().stood?.held;
  if (!held) throw new Error('no text');
  const place = { version: held.version, previous: held.hash };
  return channel.put(by, 'snapshot', writeText(said('Plan', words)), place);
}

const nobodyWrites = (d: SealedDocument) =>
  expect(type(d, '!')).rejects.toThrow('document-unsettled');

/** Everyone has the same text, version and place in the chain, and writes
 * on. */
async function together(words: string, ...devices: SealedDocument[]) {
  await all(...devices);
  await all(...devices);
  const [first] = devices;
  if (!first) return;
  for (const d of devices) {
    expect(d.shown().phase).toBe('following');
    expect(reads(d)).toEqual(['Plan', words]);
    expect(d.shown().stood?.held.hash).toBe(first.shown().stood?.held.hash);
  }
  await type(first, ' and on');
  await all(...devices);
  for (const d of devices) expect(reads(d)).toEqual(['Plan', `${words} and on`]);
}

/** Adds a member to the group, whose device can open nothing yet. */
async function added(channel: Channel, by: Person, who: Person) {
  await by.device.invite(channel.channelId, who.userId);
  const d = channel.on(who);
  await d.load();
  expect(d.shown().phase).toBe('waiting');
  return d;
}

test('a snapshot at each epoch: the first device at the newest version seals it, the others agree', async () => {
  const { channel, alice, dora, a, b, c } = await three(['dora']);
  await type(a, ' two');
  await all(b, c);
  const d = await added(channel, alice, dora);
  await b.heard(true);
  await c.heard(true);
  await all(a, d);
  expect(channel.listed.entries.map((e) => e.kind)).toEqual(['snapshot', 'commit', 'snapshot']);
  await together('one two', a, b, c, d);
});

test('an edit after the epoch changed seals the text first, so who was added can read it', async () => {
  const { channel, alice, dora, a, b } = await three(['dora']);
  await alice.device.invite(channel.channelId, dora.userId);
  await expect(type(b, ' two')).rejects.toThrow('document-behind');
  await type(b, ' two');
  const d = channel.on(dora);
  await d.load();
  await together('one two', a, b, d);
});

test('a snapshot when half the retention period has passed', async () => {
  const { channel, a, b } = await three();
  await type(a, ' two');
  channel.listed.due = true;
  await all(b, a);
  expect(channel.listed.entries.map((e) => e.kind)).toEqual(['snapshot', 'commit', 'snapshot']);
  await together('one two', a, b);
});

test('a snapshot with a wrong text: each other device objects, nobody writes, and one is chosen', async () => {
  const { channel, carol, a, b, c } = await three();
  await wrongSnapshot(channel, carol, a, 'lost');
  await all(a, b, a);
  expect(a.shown().contest?.options.map((o) => o.text?.doc.textContent)).toEqual([
    'lost',
    'one',
    'one',
  ]);
  expect(channel.listed.entries).toHaveLength(2);
  await nobodyWrites(a);
  await nobodyWrites(b);
  await b.settle(optionSaying(b.shown(), 'one'));
  await together('one', a, b, c);
});

test('the snapshot itself may be chosen', async () => {
  const { channel, carol, a, b, c } = await three();
  await wrongSnapshot(channel, carol, a, 'better');
  await all(a, b);
  await a.settle(optionSaying(a.shown(), 'better'));
  await together('better', a, b, c);
});

test('a late objection: edits made since are not in the text chosen', async () => {
  const { channel, alice, carol, a, b } = await three();
  await wrongSnapshot(channel, carol, a, 'lost');
  // Who opens the document now starts from the snapshot and writes on it.
  await alice.device.documents.texts.forget(channel.channelId, channel.documentId);
  const fresh = channel.on(alice);
  await fresh.load();
  await type(fresh, ' but edited');
  expect(reads(fresh)).toEqual(['Plan', 'lost but edited']);
  // Bob's device comes back and compares.
  await b.heard();
  await fresh.heard();
  expect(fresh.shown().phase).toBe('contested');
  expect([...fresh.shown().editors.entries()]).toEqual([[alice.userId, 1]]);
  await nobodyWrites(fresh);
  await fresh.settle(optionSaying(fresh.shown(), 'one'));
  await together('one', fresh, b);
});

/** Bob is shown another edit than Alice and Carol; then the lists are one
 * again. */
async function split(later: string[] = []) {
  const all3 = await three(later);
  const { channel, bob, a, c } = all3;
  const forked = channel.listed.fork();
  await bob.device.documents.texts.forget(channel.channelId, channel.documentId);
  const b = channel.on(bob, forked);
  await b.load();
  await type(b, ' for Bob');
  await type(a, ' for most');
  await c.heard();
  await type(c, ' of us');
  const heal = (l: Listed) => {
    forked.entries = l.entries;
    forked.objections = l.objections;
  };
  heal(channel.listed);
  return { ...all3, b };
}

test('a split: the half that finds it seals its text, the others object, and one is chosen', async () => {
  const { a, b, c } = await split();
  await b.heard();
  expect(b.shown().stood?.split?.why).toBe('split');
  await all(a, c, b);
  for (const d of [a, b, c]) expect(d.shown().phase).toBe('contested');
  await b.settle(optionSaying(b.shown(), 'one for most of us'));
  await together('one for most of us', a, b, c);
});

test('after a split the smaller half’s text can be chosen as well', async () => {
  const { a, b, c } = await split();
  await all(b, a, c, b);
  await a.settle(optionSaying(a.shown(), 'one for Bob'));
  await together('one for Bob', a, b, c);
});

test('the epoch changes before anyone chose: the texts are sealed again and one is chosen', async () => {
  const { channel, alice, dora, a, b, c } = await split(['dora']);
  await all(b, a, c, b);
  expect(b.shown().phase).toBe('contested');
  const d = await added(channel, alice, dora);
  await a.heard(true);
  await b.heard(true);
  await c.heard(true);
  await all(a, b, c, d);
  await all(a, b, c, d);
  expect(d.shown().phase).toBe('contested');
  await d.settle(optionSaying(d.shown(), 'one for most of us'));
  await together('one for most of us', a, b, c, d);
});

test('a settling that names a text nobody sealed stops every device, and it is healed', async () => {
  const { channel, carol, a, b } = await three();
  await wrongSnapshot(channel, carol, a, 'lost');
  await all(a, b);
  const last = await carol.device.documents.open(channel.channelId, [
    channel.listed.entries.at(-1)?.sealed ?? '',
  ]);
  const previous = last[0]?.hash ?? '';
  const settling = { version: 2, previous, names: 'nothing' };
  await channel.put(carol, 'settling', JSON.stringify({ v: 1 }), settling);
  await a.heard();
  expect(a.shown().stood?.split?.why).toBe('snapshot');
  await together('one', a, b);
});

test('a device that was away while a text was chosen takes the one chosen', async () => {
  const { channel, carol, a, b, c } = await three();
  await wrongSnapshot(channel, carol, a, 'lost');
  await a.heard();
  await a.settle(optionSaying(a.shown(), 'one'));
  await type(a, ' two');
  await together('one two', a, b, c);
});

test('two members find the same split at once', async () => {
  const { channel, carol, a, b } = await three();
  const forked = channel.listed.fork();
  await carol.device.documents.texts.forget(channel.channelId, channel.documentId);
  const c = channel.on(carol, forked);
  await c.load();
  await type(c, ' here');
  await type(a, ' there');
  await type(a, ' twice');
  forked.entries = channel.listed.entries;
  forked.objections = channel.listed.objections;
  await Promise.all([a.heard(), b.heard(), c.heard()]);
  await all(a, b, c);
  await all(a, b, c);
  await a.settle(optionSaying(a.shown(), 'one there twice'));
  await together('one there twice', a, b, c);
});

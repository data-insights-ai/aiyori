// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document's entries among the members' devices: each opens with
// the sender the group names, whatever that sender wrote in the chat since;
// one moved to another place, changed or of another kind of thing is none;
// who joined later cannot open what came before; and what a device keeps of
// a text, with its snapshots in the key backup.
import type { Client } from '../client';
import { secretGraceMs } from '../groups';
import { World, person, restored, text } from '../testing';
import type { EntryHead } from './entry';
import type { KeptSnapshot } from './texts';

const channel = crypto.randomUUID();
const documentId = crypto.randomUUID();

const head = (over: Partial<EntryHead> = {}): EntryHead => ({
  kind: 'commit',
  documentId,
  version: 3,
  ref: crypto.randomUUID(),
  schema: 2,
  previous: 'before',
  others: ['elsewhere'],
  ...over,
});

/** Alice and Bob in the channel's group; Carol a member not added yet. */
async function group() {
  const w = new World();
  const people = [
    await person(w, 'alice'),
    await person(w, 'bob'),
    await person(w, 'carol'),
  ] as const;
  const [alice, bob, carol] = people;
  w.members.set(channel, new Set(people.map((p) => p.userId)));
  await alice.device.send(channel, text('hello'));
  await alice.device.invite(channel, bob.userId);
  return { w, alice, bob, carol };
}

const one = async (c: Client, sealed: string, at = channel) => {
  const [opened] = await c.documents.open(at, [sealed]);
  if (!opened) throw new Error('nothing');
  return opened;
};

test('an entry opens on every member’s device with its sender and all it says in clear', async () => {
  const { alice, bob } = await group();
  const h = head({ names: 'chosen' });
  const entry = await alice.device.documents.seal(channel, h, 'the text');
  // Past what the sender's message ratchet keeps.
  for (let i = 0; i < 12; i++) await alice.device.send(channel, text(String(i)));
  const opened = await one(bob.device, entry.sealed);
  expect(opened).toMatchObject({
    state: 'open',
    hash: entry.hash,
    head: h,
    at: entry.at,
    sender: { userId: alice.userId, verified: true },
    plain: 'the text',
  });
  expect(entry.sealed).not.toContain('the text');
});

test('an entry says once its sender left the channel', async () => {
  const { w, alice, bob } = await group();
  const { sealed } = await bob.device.documents.seal(channel, head(), 'the text');
  expect(await one(alice.device, sealed)).toMatchObject({ state: 'open', left: false });
  w.members.get(channel)?.delete(bob.userId);
  expect(await one(alice.device, sealed)).toMatchObject({ state: 'open', left: true });
});

test('an entry changed in any of its clear parts, or shown in another channel, is none', async () => {
  const { w, alice, bob } = await group();
  const { sealed } = await alice.device.documents.seal(channel, head(), 'the text');
  const env = JSON.parse(sealed) as Record<string, unknown>;
  const changes: Record<string, unknown> = {
    k: 'snapshot',
    d: crypto.randomUUID(),
    b: 4,
    r: 'other',
    m: 3,
    p: 'other',
    o: [],
    t: 'x',
    n: env.c,
    c: env.n,
    s: env.n,
  };
  for (const [part, value] of Object.entries(changes))
    expect(await one(bob.device, JSON.stringify({ ...env, [part]: value })), part).toMatchObject({
      state: 'none',
    });
  // Bob signs none in Alice's name.
  const leaf = (env.l as number) === 0 ? 1 : 0;
  expect((await one(bob.device, JSON.stringify({ ...env, l: leaf }))).state).toBe('none');
  expect((await one(bob.device, 'no entry')).state).toBe('none');

  const other = crypto.randomUUID();
  w.members.set(other, new Set([alice.userId, bob.userId]));
  await alice.device.send(other, text('hello'));
  await alice.device.invite(other, bob.userId);
  expect((await one(bob.device, sealed, other)).state).toBe('none');
});

test('who joined later cannot open what came before, and an old epoch’s closes after the grace window', async () => {
  const { alice, bob, carol } = await group();
  const early = await alice.device.documents.seal(channel, head(), 'early');
  expect(await one(bob.device, early.sealed)).toMatchObject({ state: 'open' });
  await alice.device.invite(channel, carol.userId);
  expect(await one(carol.device, early.sealed)).toMatchObject({ state: 'unknown' });
  const late = await alice.device.documents.seal(channel, head(), 'late');
  expect(late.at.e).toBeGreaterThan(early.at.e);
  expect(await one(carol.device, late.sealed)).toMatchObject({ state: 'open', plain: 'late' });

  // Reached the later epoch now; then its secret goes.
  expect(await one(bob.device, early.sealed)).toMatchObject({ state: 'open' });
  vi.setSystemTime(Date.now() + secretGraceMs + 60_000);
  expect(await one(bob.device, early.sealed)).toMatchObject({
    state: 'closed',
    sender: { userId: alice.userId },
  });
});

test('a text is kept by its latest version; another entry under the same version is refused', async () => {
  const { alice } = await group();
  const { texts } = alice.device.documents;
  const at = (version: number, hash: string) => ({
    channelId: channel,
    documentId,
    messageId: 'm',
    version,
    hash,
    words: hash,
    state: {},
  });
  expect(await texts.keep(at(2, 'b'), [])).toBe(true);
  expect(await texts.keep(at(1, 'a'), [])).toBe(true);
  expect(await texts.keep(at(2, 'fork'), ['b', 'fork'])).toBe(false);
  expect((await texts.text(channel, documentId))?.hash).toBe('b');
  // A later one has to follow what is kept.
  expect(await texts.keep(at(3, 'c'), ['fork'])).toBe(false);
  expect((await texts.text(channel, documentId))?.hash).toBe('b');
  expect(await texts.keep(at(3, 'c'), ['a', 'b'])).toBe(true);
  expect(await texts.keep(at(1, 'chosen'))).toBe(true);
  expect((await texts.text(channel, documentId))?.hash).toBe('chosen');
});

test('a snapshot larger than a backup entry comes back whole on a restored device', async () => {
  const { alice } = await group();
  const kept: KeptSnapshot = {
    channelId: channel,
    documentId,
    version: 1,
    hash: 'h',
    sender: { userId: alice.userId, deviceId: 'd', verified: true },
    plain: 'ä'.repeat(120_000),
  };
  await alice.device.documents.texts.keepSnapshot(kept);
  const { opened, device: phone } = await restored(alice);
  await phone.documents.texts.restore(opened.snapshots);
  expect(await phone.documents.texts.snapshots(channel, documentId, [kept.version])).toEqual([
    kept,
  ]);
  // No longer listed by the server: its period is over.
  expect(await phone.documents.texts.snapshots(channel, documentId, [])).toEqual([]);
  expect(await phone.documents.texts.snapshots(channel, documentId, [kept.version])).toEqual([]);
});

test('a deleted document is remembered, whatever this device had of it', async () => {
  const { alice } = await group();
  const { texts } = alice.device.documents;
  const sender = { userId: alice.userId, deviceId: 'd', verified: true };
  const snapshot = (id: string, version: number): KeptSnapshot => ({
    channelId: channel,
    documentId: id,
    version,
    hash: `h${String(version)}`,
    sender,
    plain: 'secret',
  });
  const [read, edited, unknown] = [crypto.randomUUID(), crypto.randomUUID(), crypto.randomUUID()];
  await texts.keepSnapshot(snapshot(read, 4));
  await texts.keepSnapshot(snapshot(read, 2));
  await texts.keepDraft(channel, edited, '0', 'secret');
  expect(await texts.knows(read)).toBe(true);
  expect(await texts.knows(edited)).toBe(true);
  expect((await texts.kept(channel)).sort()).toEqual([read, edited].sort());
  for (const id of [read, edited, unknown]) await texts.forget(channel, id);
  expect(await texts.kept(channel)).toEqual([]);
  // Told twice, it still knows the version.
  await texts.forget(channel, read);
  expect(await texts.text(channel, read)).toMatchObject({ deleted: true, version: 4, hash: 'h4' });
  expect(await texts.text(channel, edited)).toMatchObject({ deleted: true, version: 0 });
  expect(await texts.knows(read)).toBe(true);
  expect(await texts.knows(edited)).toBe(true);
  expect(await texts.knows(unknown)).toBe(false);
  expect(await texts.draft(channel, edited, '0')).toBeUndefined();
  // The key backup does not bring its texts back.
  await texts.restore([snapshot(read, 4)]);
  expect(await texts.snapshots(channel, read, [2, 4])).toEqual([]);
});

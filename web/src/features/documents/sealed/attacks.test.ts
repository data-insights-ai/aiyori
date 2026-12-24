// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A server that works with one member's device to bring a text past the
// others: with entries it made up, old ones shown again, and different ones
// for each window of a device.
import { secretGraceMs } from '../../encryption/crypto/groups';
import { schemaNumber } from '../schemaNumber';
import { contestOf } from './contest';
import { hashOf, writeEdit, writeText } from './text';
import { Channel, type Person, engineOf, reads, said, type } from './testing';

async function pair(later: string[] = []) {
  const { channel, people } = await Channel.with(['alice', 'bob'], later);
  const [alice, bob, carol] = people as [Person, Person, Person];
  const a = channel.on(alice);
  const b = channel.on(bob);
  await a.load();
  await b.load();
  return { channel, alice, bob, carol, a, b };
}

const held = (d: { shown: ReturnType<Channel['on']>['shown'] }) => {
  const h = d.shown().stood?.held;
  if (!h) throw new Error('no text');
  return h;
};

/** Lists an entry nobody signed, that claims an epoch, on top of what is
 * there, and a snapshot of Alice's device that follows it. */
async function madeUp(channel: Channel, alice: Person, epoch: number, previous: string) {
  const ref = crypto.randomUUID();
  const place = { v: 1, k: 'commit', g: 0, e: epoch, l: 0, d: channel.documentId, b: 1, r: ref };
  const seal = { n: 'AAAA', c: 'AAAA', s: 'AAAA' };
  const sealed = JSON.stringify({ ...place, m: schemaNumber, p: previous, o: [], ...seal });
  const by = alice.userId;
  channel.listed.entries.push({ version: 2, kind: 'commit', ref, by, at: '', sealed });
  const [made] = await alice.device.documents.open(channel.channelId, [sealed]);
  await channel.put(alice, 'snapshot', writeText(said('Plan', 'smuggled')), {
    version: 2,
    previous: made?.hash ?? '',
  });
}

test.each([
  ['before this device joined', 0, 'closed'],
  ['the group has not reached', 99, 'forged'],
])('an entry the server made up, of an epoch %s, lets no text in', async (_, epoch, why) => {
  const { channel, alice, bob, b } = await pair();
  await madeUp(channel, alice, epoch, held(b).hash);
  await b.heard();
  expect(reads(b)).toEqual(['Plan', 'one']);
  expect(b.shown().phase).not.toBe('following');
  expect(b.shown().stop?.why).toBe(why);
  const again = channel.on(bob);
  await again.load();
  expect(reads(again)).toEqual(['Plan', 'one']);
});

test('after edits whose secret is gone, a snapshot is taken on its sealer’s word, and the person is told', async () => {
  const { channel, alice, bob, carol, a, b } = await pair(['carol']);
  await type(a, ' two');
  await alice.device.invite(channel.channelId, carol.userId);
  // Bob's device reaches the new epoch and does not open the document.
  await bob.device.documents.place(channel.channelId);
  vi.setSystemTime(Date.now() + secretGraceMs + 60_000);
  await a.heard(true);
  await b.heard();
  expect(reads(b)).toEqual(['Plan', 'one two']);
  expect(b.shown().stood?.split).toEqual({ why: 'closed', version: 3, by: alice.userId });
  await b.acknowledge();
  expect(b.shown().stood?.split).toBeUndefined();
  expect(b.shown().phase).toBe('following');
});

/** Bob's document in two windows: the first took Alice's edit, the second
 * hears from another list, which ends before it. */
async function twoWindows() {
  const { channel, bob, alice, a, b } = await pair();
  const forked = channel.listed.fork();
  const window = channel.on(bob, forked);
  await window.load();
  const start = held(window).hash;
  await type(a, ' two');
  await b.heard();
  return { channel, bob, alice, b, window, forked, start };
}

/** Bob's first window took Alice's edit; the second is shown another. */
async function windows() {
  const { channel, bob, alice, b, window, forked, start } = await twoWindows();
  const base = await hashOf(said('Plan', 'one'));
  const other = writeEdit({ base, steps: [], title: 'Other' });
  const made = await channel.put(alice, 'commit', other, {
    version: 1,
    previous: start,
    listed: forked,
  });
  await window.heard();
  const kept = async () =>
    (await bob.device.documents.texts.text(channel.channelId, channel.documentId))?.hash;
  return { channel, forked, bob, alice, b, window, start, made, kept, base };
}

describe('two windows of one device shown different entries', () => {
  test('the second stops, and stays so whatever else it is shown', async () => {
    const { channel, forked, alice, b, window, made, kept } = await windows();
    const first = held(b).hash;
    const base = await hashOf(said('Other', 'one'));
    const more = writeEdit({ base, steps: [], title: 'More' });
    // Without the answer Bob's second window gave.
    forked.entries.splice(2);
    await channel.put(alice, 'commit', more, { version: 2, previous: made.hash, listed: forked });
    for (let i = 0; i < 3; i++) {
      await window.heard();
      expect(window.shown().stop?.why).toBe('split');
      expect(reads(window)).toEqual(['Plan', 'one']);
      expect(await kept()).toBe(first);
    }
    await expect(type(window, '!')).rejects.toThrow('document-unsettled');
    expect(b.shown().phase).toBe('following');
  });

  test('a settling made since ends it, and so does starting anew', async () => {
    const { channel, forked, alice, window, kept } = await windows();
    const newest = forked.entries.at(-1);
    const [answer] = await alice.device.documents.open(channel.channelId, [newest?.sealed ?? '']);
    const settling = { version: 3, previous: answer?.hash ?? '', names: answer?.hash ?? '' };
    expect(newest).toMatchObject({ version: 3, kind: 'snapshot' });
    const chosen = await channel.put(alice, 'settling', JSON.stringify({ v: 1 }), {
      ...settling,
      listed: forked,
    });
    await window.heard();
    expect(window.shown().phase).toBe('following');
    expect(await kept()).toBe(chosen.hash);

    const other = await windows();
    await other.window.startAnew();
    expect(other.window.shown().phase).toBe('following');
  });
});

test('a window goes past what another took only where members chose a text after it', async () => {
  // The first window took Alice's edit. To the second the server lists that
  // edit under another ref, then a snapshot of the text before it.
  const { channel, bob, alice, b, window, forked, start } = await twoWindows();
  const taken = held(b).hash;
  const edit = channel.listed.entries.at(-1);
  if (!edit) throw new Error('no edit');
  forked.entries.push({ ...edit, ref: crypto.randomUUID() });
  const old = writeText(said('Plan', 'one'));
  const snapshot = { version: 2, previous: start, listed: forked };
  await channel.put(alice, 'snapshot', old, snapshot);
  const kept = async () =>
    (await bob.device.documents.texts.text(channel.channelId, channel.documentId))?.hash;
  await window.heard();
  expect(window.shown().stop?.why).toBe('split');
  expect(await kept()).toBe(taken);

  // Nor where the snapshot does follow the edit this window passed over.
  forked.entries.splice(2);
  const after = { version: 2, previous: taken, others: [start], listed: forked };
  const chosen = await channel.put(alice, 'snapshot', old, after);
  await window.heard();
  expect(window.shown().stop?.why).toBe('split');
  expect(await kept()).toBe(taken);

  // A settling after both is everyone's.
  const settling = { version: 3, previous: chosen.hash, names: chosen.hash, listed: forked };
  forked.entries.splice(3);
  const settled = await channel.put(alice, 'settling', JSON.stringify({ v: 1 }), {
    ...settling,
    others: [taken],
  });
  await window.heard();
  expect(window.shown().phase).toBe('following');
  expect(await kept()).toBe(settled.hash);
});

test('a settling nobody signed ends nothing', async () => {
  const { channel, bob, alice, b, window, forked, start, made } = await windows();
  expect(window.shown().stop?.why).toBe('split');
  // The server's own settling, and a snapshot that fits this window's text.
  forked.entries.splice(2);
  const ref = crypto.randomUUID();
  const signed = JSON.parse(made.sealed) as object;
  const sealed = JSON.stringify({ ...signed, k: 'settling', b: 2, r: ref, p: made.hash });
  forked.entries.push({ version: 3, kind: 'settling', ref, by: alice.userId, at: '', sealed });
  await channel.put(alice, 'snapshot', writeText(said('Plan', 'one')), {
    version: 3,
    previous: made.hash,
    others: [start],
    listed: forked,
  });
  await window.heard();
  expect(window.shown().stop?.why).toBe('split');
  expect(reads(window)).toEqual(['Plan', 'one']);
  expect(held(b).hash).toBe(
    (await bob.device.documents.texts.text(channel.channelId, channel.documentId))?.hash,
  );
});

test('what this device could read and did not take is not forgotten over an edit it cannot open', async () => {
  const { channel, alice, bob, carol, b } = await pair(['carol']);
  // A choice of a text nobody lists, then an edit whose secret will be gone.
  const nowhere = { version: 1, previous: held(b).hash, names: 'nowhere' };
  const choice = await channel.put(alice, 'settling', JSON.stringify({ v: 1 }), nowhere);
  const edit = writeEdit({ base: 'other', steps: [], title: 'x' });
  const made = await channel.put(alice, 'commit', edit, { version: 2, previous: choice.hash });
  await alice.device.invite(channel.channelId, carol.userId);
  await bob.device.documents.place(channel.channelId);
  vi.setSystemTime(Date.now() + secretGraceMs + 60_000);
  const lost = writeText(said('Plan', 'lost'));
  await channel.put(alice, 'snapshot', lost, { version: 3, previous: made.hash });
  await b.heard();
  expect(reads(b)).toEqual(['Plan', 'one']);
  expect(b.shown().phase).not.toBe('following');
});

test('a snapshot this device refused is none of the versions it keeps', async () => {
  const { channel, alice, bob, b } = await pair();
  const place = { version: 1, previous: held(b).hash };
  const wrong = await channel.put(alice, 'snapshot', writeText(said('Plan', 'lost')), place);
  await b.heard();
  await b.heard();
  const mine = b.shown().contest?.options.find((o) => o.text?.doc.textContent === 'one');
  await b.settle(mine?.hash ?? '');
  expect(b.shown().phase).toBe('following');
  const { texts } = bob.device.documents;
  const kept = await texts.snapshots(channel.channelId, channel.documentId, [wrong.version]);
  expect(kept).toEqual([]);
});

test('a text shown again in another place cannot be chosen', async () => {
  const { channel, alice, bob, b } = await pair();
  const place = { version: 1, previous: held(b).hash };
  await channel.put(alice, 'snapshot', writeText(said('Plan', 'lost')), place);
  await b.heard();
  const { channelId, documentId, listed } = channel;
  const texts = async (version: number) => {
    const p = {
      engine: engineOf(bob.device),
      server: channel.server(bob, listed),
      channelId,
      documentId,
    };
    return (await contestOf(p, version))?.options.map((o) => o.text?.doc.textContent);
  };
  expect(await texts(2)).toEqual(['lost', 'one']);
  const [first, second] = listed.entries;
  if (!first || !second) throw new Error('entries');
  listed.objections = listed.objections.map((o) => ({ ...o, ref: crypto.randomUUID() }));
  expect(await texts(2)).toEqual(['lost', undefined]);
  listed.entries = [first, { ...first, version: 2 }];
  expect((await texts(2))?.[0]).toBeUndefined();
  listed.entries = [first, { ...second, ref: crypto.randomUUID() }];
  expect((await texts(2))?.[0]).toBeUndefined();
});

describe('a document the server said was deleted and lists again', () => {
  async function deleted() {
    const all = await pair();
    await type(all.a, ' two');
    await all.b.heard();
    await all.b.forget();
    return all;
  }

  test('neither an older list nor the same one is taken, also when opened anew', async () => {
    const { channel, bob, b } = await deleted();
    const { texts } = bob.device.documents;
    const kept = await texts.text(channel.channelId, channel.documentId);
    expect(kept).toMatchObject({ deleted: true, version: 2, words: '', state: null });
    const older = channel.listed.fork();
    older.entries.splice(1);
    await b.heard();
    for (const d of [b, channel.on(bob), channel.on(bob, older)]) {
      if (d !== b) await d.load();
      expect(d.shown().stop).toEqual({ why: 'deleted', version: 2 });
      expect(reads(d)).toBeUndefined();
    }
  });

  test('the person starts from what is stored now', async () => {
    const { channel, bob, b } = await deleted();
    await b.startAnew();
    expect(reads(b)).toEqual(['Plan', 'one two']);
    const again = channel.on(bob);
    await again.load();
    expect(reads(again)).toEqual(['Plan', 'one two']);
  });

  test('a window that did not hear of it keeps nothing', async () => {
    const { channel, bob, a, b } = await pair();
    const window = channel.on(bob);
    await window.load();
    await b.forget();
    await type(a, ' two');
    await window.heard();
    expect(window.shown().stop?.why).toBe('split');
    const { texts } = bob.device.documents;
    expect((await texts.text(channel.channelId, channel.documentId))?.deleted).toBe(true);
  });
});

test('a comment on words the text does not have is left without any, also one kept before', async () => {
  const { channel, bob, a, b } = await pair();
  const far: [string, [number, number]][] = [
    ['far', [1, 4000]],
    ['before', [-3, 2]],
    ['turned', [3, 1]],
    ['between', [1.5, 2]],
  ];
  await b.place(far.map(([id, range]) => ({ id, version: 1, range })));
  await b.place([{ id: 'good', version: 1, range: [1, 3] }]);
  expect(b.shown().stood?.placed.ranges).toEqual({ good: [1, 3] });
  await type(a, ' two');
  await b.heard();
  const { texts } = bob.device.documents;
  const kept = await texts.text(channel.channelId, channel.documentId);
  if (!kept) throw new Error('no text');
  const state = { ...(kept.state as object), ranges: Object.fromEntries(far) };
  await texts.keep({ ...kept, state });
  const again = channel.on(bob);
  await again.load();
  expect(again.shown().phase).toBe('following');
  expect(again.shown().stood?.placed.ranges).toEqual({});
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document among members' devices whose server forks, reorders,
// replays or changes what it lists: a device stops, says why, and never
// takes in what does not follow. Commits that break a rule are left out by
// everyone alike.
import type { Membership } from '../../encryption/crypto/groups';
import { schemaNumber } from '../schemaNumber';
import { hashOf, writeEdit, writeText } from './text';
import { Channel, type Listed, type Person, reads, said, type } from './testing';
import type { SealedDocument } from './document';

/** Why a device stopped, also once it sealed its own text for the others
 * to compare and goes on from there. */
const stop = (d: SealedDocument) => (d.shown().stop ?? d.shown().stood?.split)?.why;
const standing = async (channel: Channel, p: Person, listed?: Listed) => {
  const d = channel.on(p, listed);
  await d.load();
  return d;
};

const standsAlike = (a: SealedDocument, b: SealedDocument) =>
  a.shown().stood?.held.hash === b.shown().stood?.held.hash;

/** Alice and Bob with the document open; its first snapshot says "one". */
async function pair() {
  const { channel, people } = await Channel.with(['alice', 'bob']);
  const [alice, bob] = people as [Person, Person];
  const a = await standing(channel, alice);
  const b = await standing(channel, bob);
  return { channel, alice, bob, a, b };
}

test('members write in turn and rename; each device has the same text', async () => {
  const { a, b, channel } = await pair();
  await type(a, ' two');
  await b.heard();
  await type(b, ' three');
  await a.heard();
  await a.rename('Plan B');
  await b.heard();
  expect(reads(a)).toEqual(['Plan B', 'one two three']);
  expect(reads(b)).toEqual(reads(a));
  expect(b.shown().phase).toBe('following');
  // The server has neither the text nor the title.
  expect(JSON.stringify(channel.listed)).not.toMatch(/three|Plan/);
});

test('an edit made on an older version is refused; the device takes what came first', async () => {
  const { a, b } = await pair();
  await type(a, ' two');
  await expect(type(b, ' late')).rejects.toThrow('document-behind');
  await b.heard();
  expect(reads(b)).toEqual(['Plan', 'one two']);
});

test('a device opened again goes on from what it kept, without the server’s earlier entries', async () => {
  const { channel, bob, a, b } = await pair();
  await type(a, ' two');
  await b.heard();
  await type(a, ' three');
  channel.listed.entries.splice(0, 2);
  const again = await standing(channel, bob);
  expect(reads(again)).toEqual(['Plan', 'one two three']);
});

test('two halves shown different edits: the first entry that reaches the other half stops it', async () => {
  const { channel, people } = await Channel.with(['alice', 'bob', 'carol']);
  const [alice, bob, carol] = people as [Person, Person, Person];
  const a = await standing(channel, alice);
  const b = await standing(channel, bob);
  const forked = channel.listed.fork();
  const other = await standing(channel, carol, forked);
  await type(a, ' for some');
  await type(other, ' for others');
  await type(a, ' more');
  // The server lists the halves together again, for Bob.
  await b.heard();
  expect(reads(b)).toEqual(['Plan', 'one for some more']);
  forked.entries.splice(0, forked.entries.length, ...channel.listed.entries);
  await other.heard();
  expect(reads(other)).toEqual(['Plan', 'one for others']);
  expect(stop(other)).toBe('split');
});

describe('a server that changes what it lists', () => {
  /** What Bob's device makes of the list after `lie`. */
  async function after(lie: (listed: Listed) => void) {
    const { channel, a, b } = await pair();
    await type(a, ' two');
    await type(a, ' three');
    await type(a, ' four');
    lie(channel.listed);
    await b.heard();
    return b;
  }

  test('an entry left out', async () => {
    const b = await after((l) => l.entries.splice(2, 1));
    expect(b.shown().dropped).toEqual([]);
    expect(reads(b)).toEqual(['Plan', 'one two']);
    expect(stop(b)).toBe('gap');
  });

  test('an entry left out with the rest renumbered', async () => {
    const b = await after((l) => {
      l.entries.splice(2, 1);
      l.entries = l.entries.map((e, i) => ({ ...e, version: i + 1 }));
    });
    expect(reads(b)).toEqual(['Plan', 'one two']);
    expect(stop(b)).toBe('forged');
  });

  test('two entries the other way round', async () => {
    const b = await after((l) => {
      const [first, two, three, four] = l.entries;
      if (!first || !two || !three || !four) throw new Error('entries');
      l.entries = [first, { ...three, version: 2 }, { ...two, version: 3 }, four];
    });
    expect(reads(b)).toEqual(['Plan', 'one']);
    expect(stop(b)).toBe('forged');
  });

  test('an entry listed again as a newer one', async () => {
    const b = await after((l) => {
      const again = l.entries[1];
      if (again) l.entries.push({ ...again, version: 5 });
    });
    expect(reads(b)).toEqual(['Plan', 'one two three four']);
    expect(stop(b)).toBe('forged');
  });

  test('an entry under another member’s name', async () => {
    const b = await after((l) => {
      l.entries = l.entries.map((e) => (e.version === 3 ? { ...e, by: crypto.randomUUID() } : e));
    });
    expect(stop(b)).toBe('forged');
    expect(reads(b)).toEqual(['Plan', 'one two']);
  });

  test('a list that ends before what the device accepted', async () => {
    const { channel, a, b } = await pair();
    await type(a, ' two');
    await b.heard();
    channel.listed.entries.pop();
    await b.heard();
    expect(stop(b)).toBe('back');
    await expect(type(b, '!')).rejects.toThrow('document-unsettled');
    await b.startAnew();
    expect(reads(b)).toEqual(['Plan', 'one']);
    expect(b.shown().phase).toBe('following');
  });
});

test('another entry under a version a second window accepted stops that window', async () => {
  const { channel, bob, a, b } = await pair();
  const forked = channel.listed.fork();
  const window = await standing(channel, bob, forked);
  await type(a, ' two');
  await b.heard();
  await channel.put(
    bob,
    'commit',
    writeEdit({ base: await hashOf(said('Plan', 'one')), steps: [], title: 'Other' }),
    { version: 1, previous: b.shown().stood?.held.snapshot.hash ?? '', listed: forked },
  );
  await window.heard();
  expect(stop(window)).toBe('split');
});

describe('a member’s device that keeps to no rule', () => {
  const steps = (content: unknown) => [
    { stepType: 'replace', from: 0, to: 0, slice: { content: [content] } },
  ];
  const deep = (n: number): unknown =>
    n === 0 ? { type: 'paragraph' } : { type: 'blockquote', content: [deep(n - 1)] };

  test.each([
    ['a block of no kind', steps({ type: 'nothing' })],
    [
      'a link to a script',
      steps({
        type: 'paragraph',
        content: [
          {
            type: 'text',
            text: 'x',
            marks: [{ type: 'link', attrs: { href: 'javascript:alert(1)' } }],
          },
        ],
      }),
    ],
    ['a value no editor makes', steps({ type: 'heading', attrs: { level: 9 } })],
    ['blocks too deep', steps(deep(40))],
    [
      'too many blocks',
      steps({
        type: 'blockquote',
        content: Array.from({ length: 2100 }, () => ({ type: 'paragraph' })),
      }),
    ],
    ['too many steps', Array.from({ length: 201 }, () => steps({ type: 'paragraph' })[0])],
    ['a step that does not fit', [{ stepType: 'replace', from: 50, to: 60 }]],
    ['no steps at all', 'steps'],
  ])('%s: everyone leaves the commit out, names its sender and goes on', async (_, bad) => {
    const { channel, bob, a, b } = await pair();
    const at = a.shown().stood?.held;
    if (!at) throw new Error('no text');
    const plain = JSON.stringify({ v: 1, base: at.base, steps: bad });
    await channel.put(bob, 'commit', plain, { version: 1, previous: at.hash });
    await a.heard();
    await b.heard();
    for (const d of [a, b]) {
      expect(reads(d)).toEqual(['Plan', 'one']);
      expect(d.shown().dropped).toMatchObject([{ version: 2, by: bob.userId }]);
      expect(d.shown().phase).toBe('following');
    }
    await type(a, ' two');
    await b.heard();
    expect(reads(b)).toEqual(['Plan', 'one two']);
  });

  test('a commit of a later schema asks to reload', async () => {
    const { channel, bob, a } = await pair();
    const at = a.shown().stood?.held;
    if (!at) throw new Error('no text');
    const plain = writeEdit({ base: at.base, steps: [] });
    const place = { version: 1, previous: at.hash, schema: schemaNumber + 1 };
    await channel.put(bob, 'commit', plain, place);
    await a.heard();
    expect(stop(a)).toBe('outdated');
    await expect(type(a, '!')).rejects.toThrow('document-outdated');
  });

  test('a commit made on another text is not taken', async () => {
    const { channel, bob, a } = await pair();
    const at = a.shown().stood?.held;
    if (!at) throw new Error('no text');
    const plain = writeEdit({ base: 'another', steps: [], title: 'Wrong' });
    await channel.put(bob, 'commit', plain, { version: 1, previous: at.hash });
    await a.heard();
    expect(reads(a)).toEqual(['Plan', 'one']);
    expect(stop(a)).toBe('text');
  });

  test('an entry sealed in an epoch before the last one’s is not taken', async () => {
    const { channel, people } = await Channel.with(['alice', 'bob', 'mallory'], ['carol']);
    const [alice, , mallory, carol] = people as [Person, Person, Person, Person];
    const a = await standing(channel, alice);
    // Mallory's device keeps the epoch's state, as one removed since could.
    const groups = (mallory.device as unknown as { groups: Membership }).groups;
    const before = await groups.sync(channel.channelId);
    if (!before) throw new Error('not in the group');
    await alice.device.invite(channel.channelId, carol.userId);
    await a.heard(true);
    const at = a.shown().stood?.held;
    if (!at) throw new Error('no text');
    expect(at.version).toBe(2);
    const head = {
      kind: 'commit' as const,
      documentId: channel.documentId,
      version: 2,
      ref: 'late',
      schema: schemaNumber,
      previous: at.hash,
      others: [],
    };
    const plain = writeEdit({ base: at.base, steps: [], title: 'Mallory' });
    const { documents } = mallory.device;
    const { sealed } = await documents.sealIn(channel.channelId, before.state, head, plain);
    const by = mallory.userId;
    channel.listed.entries.push({ version: 3, kind: 'commit', ref: 'late', by, at: '', sealed });
    await a.heard();
    expect(stop(a)).toBe('order');
    expect(reads(a)).toEqual(['Plan', 'one']);
  });
});

test('comments’ words move with each entry, and a snapshot carries them to who starts from it', async () => {
  const { channel, people } = await Channel.with(['alice', 'bob'], ['carol']);
  const [alice, bob, carol] = people as [Person, Person, Person];
  const a = await standing(channel, alice);
  const b = await standing(channel, bob);
  await a.place([{ id: 'reply', version: 1, range: [1, 4] }]);
  await b.restore(said('Plan', 'zero', 'one').doc);
  await a.heard();
  expect(a.shown().stood?.placed.ranges.reply).toEqual([7, 10]);
  // Written before the entries this device has seen meanwhile.
  await b.place([{ id: 'reply', version: 1, range: [1, 4] }]);
  expect(b.shown().stood?.placed.ranges.reply).toEqual([7, 10]);
  await alice.device.invite(channel.channelId, carol.userId);
  await a.heard(true);
  const c = await standing(channel, carol);
  expect(reads(c)).toEqual(['Plan', 'zero', 'one']);
  expect(c.shown().stood?.placed.ranges.reply).toEqual([7, 10]);
});

test('a snapshot’s writer cannot set a comment outside the text', async () => {
  const { channel, people } = await Channel.with(['alice'], []);
  const [alice] = people as [Person];
  channel.listed.entries = [];
  const plain = writeText(said('Plan', 'one'), { far: [1, 400], good: [1, 2] });
  await channel.put(alice, 'snapshot', plain, { version: 0, previous: '' });
  const a = await standing(channel, alice);
  expect(a.shown().stood?.placed.ranges).toEqual({ good: [1, 2] });
});

describe('an earlier version larger than one edit may be', () => {
  const many = (n: number, words: string) =>
    said('Plan', ...Array.from({ length: n }, () => words));

  test('is restored in several, and every device has it', async () => {
    const { channel, a, b } = await pair();
    // Emoji, so an edit may end within a character; then one paragraph.
    for (const { doc } of [many(600, '👩‍👧 '.repeat(100)), many(1, 'word '.repeat(120_000))]) {
      await a.restore(doc);
      await b.heard();
      for (const d of [a, b]) {
        expect(d.shown().phase).toBe('following');
        expect(d.shown().stood?.held.text.doc.eq(doc)).toBe(true);
      }
    }
    const commits = channel.listed.entries.filter((e) => e.kind === 'commit');
    expect(commits.length).toBeGreaterThan(4);
    await type(a, ' and on');
    await b.heard();
    expect(standsAlike(a, b)).toBe(true);
  });

  test('what someone writes between two of them stays among the versions', async () => {
    const { channel, alice, bob, a, b } = await pair();
    const commits = () =>
      channel.listed.entries.filter((e) => e.kind === 'commit' && e.by === alice.userId).length;
    let wrote = false;
    channel.before = async (by, kind) => {
      if (wrote || by !== alice || kind !== 'commit' || commits() !== 1) return;
      wrote = true;
      await b.heard();
      await type(b, 'in between');
    };
    const { doc } = many(1, 'word '.repeat(120_000));
    await a.restore(doc);
    expect(a.shown().stood?.held.text.doc.eq(doc)).toBe(true);
    const snapshots = channel.listed.entries.filter((e) => e.kind === 'snapshot');
    const read = await bob.device.documents.open(
      channel.channelId,
      snapshots.map((e) => e.sealed),
    );
    const texts = read.map((o) => (o.state === 'open' ? o.plain : ''));
    expect(texts.filter((plain) => plain.includes('in between'))).toHaveLength(1);
    await b.heard();
    expect(standsAlike(a, b)).toBe(true);
  });

  test('is refused where it breaks a rule, and nothing changes', async () => {
    const { channel, a, b } = await pair();
    await expect(a.restore(many(2001, 'x').doc)).rejects.toThrow('breaks a rule');
    await b.heard();
    for (const d of [a, b]) expect(reads(d)).toEqual(['Plan', 'one']);
    expect(channel.listed.entries).toHaveLength(1);
  });
});

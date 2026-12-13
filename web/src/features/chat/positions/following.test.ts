// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { moved, patched } from './following';

type Channel = components['schemas']['Channel'];
type Head = components['schemas']['ChannelHead'];

const head = (channelId: string, at: Partial<Head> = {}): Head => ({
  channelId,
  seq: 5,
  lastMsgSeq: 4,
  lastBroadcastSeq: 0,
  lastMetaSeq: 1,
  readSeq: 4,
  ...at,
});

const entry = (id: string, kind: Channel['kind'] = 'public'): Channel =>
  ({ id, kind, head: head(id) }) as Channel;

// A channel that only got messages or was read shows what its head says,
// so its entry is patched from the sync and not refetched; what the head
// does not carry refetches: a direct conversation's count, a mention of
// the whole channel counted, a change of name, settings or members, one
// the list lacks, and one a personal change names. An edit or a reaction
// moves the position alone, and its entry stays as it is.
test('a head that says enough patches its entry; the rest refetch', () => {
  const list = [
    entry('edited'),
    // Unread already: a new message keeps it so.
    unreadEntry('posted', true),
    entry('direct', 'direct'),
    entry('broadcast'),
    entry('renamed'),
    entry('mentioned'),
    entry('named'),
  ];
  const { refetch, patch } = moved(list, {
    cursor: 'c',
    reset: false,
    channels: [
      head('edited', { seq: 9 }),
      head('posted', { seq: 6, lastMsgSeq: 6 }),
      head('direct', { seq: 6, lastMsgSeq: 6 }),
      head('broadcast', { seq: 6, lastMsgSeq: 6, lastBroadcastSeq: 6 }),
      head('renamed', { seq: 6, lastMetaSeq: 6 }),
      head('mentioned', { seq: 6, lastMsgSeq: 6 }),
      head('joined'),
    ],
    changes: [
      { kind: 'channels.changed', channelId: 'named' },
      { kind: 'mention.added', channelId: 'mentioned' },
      { kind: 'message.saved', channelId: 'edited' },
    ],
    threads: [],
  });
  expect([...patch.keys()]).toEqual(['posted']);
  expect(refetch.sort()).toEqual([
    'broadcast',
    'direct',
    'joined',
    'mentioned',
    'named',
    'renamed',
  ]);
});

const unreadEntry = (id: string, unread: boolean, at: Partial<Head> = {}): Channel =>
  ({ id, kind: 'public', unread, head: head(id, at) }) as Channel;

// The head's positions only bound what the server counts unread (messages
// of others, not deleted). Ada's unread message was deleted and her entry
// came back read with her read position behind; her own message then
// moves lastMsgSeq without her read position: the head would say unread,
// the server says read. A read entry that would turn unread refetches; an
// unread one stays patched, and one that becomes read is patched read.
test('an entry turns from read to unread only by its refetch', () => {
  const sync = (heads: Head[]) => ({
    cursor: 'c',
    reset: false,
    channels: heads,
    changes: [],
    threads: [],
  });
  const behind = { seq: 6, lastMsgSeq: 5, readSeq: 4 };
  const own = head('c', { seq: 7, lastMsgSeq: 7, readSeq: 4 });
  const read = moved([unreadEntry('c', false, behind)], sync([own]));
  expect(read.refetch).toEqual(['c']);
  expect(read.patch.size).toBe(0);
  const busy = moved([unreadEntry('c', true, behind)], sync([own]));
  expect([...busy.patch.keys()]).toEqual(['c']);
  const caughtUp = head('c', { seq: 8, lastMsgSeq: 7, readSeq: 7 });
  const done = moved([unreadEntry('c', true, behind)], sync([caughtUp]));
  expect(patched([unreadEntry('c', true, behind)], done.patch, 'now')[0]?.unread).toBe(false);
  expect(patched([unreadEntry('c', true, behind)], busy.patch, 'now')[0]?.unread).toBe(true);
});

// A sync read before a load of the whole list must not put its older head
// over the newer one the load brought.
test("a head older than the entry's changes nothing", () => {
  const entry = unreadEntry('c', false, { seq: 9, lastMsgSeq: 9, readSeq: 9 });
  const older = head('c', { seq: 7, lastMsgSeq: 7, readSeq: 4 });
  const asked = moved([entry], {
    cursor: 'c',
    reset: false,
    channels: [older],
    changes: [],
    threads: [],
  });
  expect(asked.refetch).toEqual([]);
  expect(asked.patch.size).toBe(0);
  expect(patched([entry], new Map([['c', older]]), 'now')).toEqual([entry]);
});

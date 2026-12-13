// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { movedThreads, placed, threadsAnew } from './threads';

type FollowedThread = components['schemas']['FollowedThread'];

const thread = (id: string, lastReplyId: string, seq = 1): FollowedThread =>
  ({ root: { id }, lastReplyId, unreadCount: 1, seq }) as FollowedThread;

const ids = (pages: { items: FollowedThread[] }[]) =>
  pages.map((p) => p.items.map((t) => t.root.id));

test('only the threads whose position moved, or that a change names, refetch', () => {
  const held = new Map([
    ['same', 3],
    ['replied', 3],
  ]);
  const roots = movedThreads(held, {
    cursor: 'c',
    reset: false,
    channels: [],
    threads: [
      { channelId: 'c', threadRootId: 'same', seq: 3 },
      { channelId: 'c', threadRootId: 'replied', seq: 4 },
      { channelId: 'c', threadRootId: 'unlisted', seq: 2 },
    ],
    changes: [
      { kind: 'thread.read', threadRootId: 'read' },
      { kind: 'mention.added', threadRootId: 'same' },
    ],
  });
  expect(roots.sort()).toEqual(['read', 'replied', 'unlisted']);
});

// A thread with a new reply moves to the top; one older than every loaded
// thread stays out while older pages are not loaded.
test('a refetched thread takes the place its newest reply gives it', () => {
  const data = {
    pageParams: [undefined, 'b'],
    pages: [
      { items: [thread('a', '9'), thread('b', '7')], nextCursor: 'b' },
      { items: [thread('c', '5'), thread('d', '3')], nextCursor: 'd' },
    ],
  };
  const out = placed(data, ['d', 'old'], [thread('d', 'a'), thread('old', '1')]);
  expect(ids(out.pages)).toEqual([['d', 'a', 'b'], ['c']]);
  const end = { ...data, pages: [{ items: [thread('a', '9')] }] };
  expect(ids(placed(end, ['old'], [thread('old', '1')]).pages)).toEqual([['a', 'old']]);
  expect(ids(placed(end, ['a'], []).pages)).toEqual([[]]);
});

// The first sync has no cursor and lists no threads: a thread that moved
// since the lists loaded is known only by loading them whole.
test('a reset, the first sync too, loads the followed threads anew', () => {
  const sync = { cursor: 'c', reset: true, channels: [], changes: [], threads: [] };
  expect(threadsAnew(sync)).toBe(true);
  expect(threadsAnew({ ...sync, reset: false })).toBe(false);
  expect(threadsAnew({ ...sync, reset: false, changes: [{ kind: 'thread.read' }] })).toBe(true);
});

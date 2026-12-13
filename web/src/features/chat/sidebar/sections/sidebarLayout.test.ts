// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Channel } from '../../queries';
import {
  addSection,
  arrange,
  defaultSections,
  moveSection,
  moveTo,
  placeSection,
  removeSection,
  sectionKey,
  shownOrder,
  sortChannels,
  openedNow,
  withUnreads,
} from './sidebarLayout';
import { stepFrom } from '../useConversationKeys';

const channel = (id: string, extra: Partial<Channel> = {}): Channel => ({
  id,
  kind: 'public',
  name: id,
  topic: '',
  description: '',
  isDefault: false,
  encrypted: false,
  createdBy: 'ada',
  createdAt: '2026-11-01T00:00:00Z',
  archived: false,
  assistantMode: 'mention',
  postingMode: 'everyone',
  readerReactions: true,
  readerReplies: true,
  linkPreviews: true,
  ...extra,
});

const a = channel('a', { lastActivityAt: '2026-11-03T00:00:00Z' });
const b = channel('b', { lastActivityAt: '2026-11-05T00:00:00Z', unread: true });
const c = channel('c', { lastActivityAt: '2026-11-04T00:00:00Z' });
const dm = channel('dm', { kind: 'direct', directMembers: ['ada', 'bob'] });
const old = channel('old', { archived: true });
const title = (x: Channel) => x.name ?? x.id;
const names = (list: Channel[]) => list.map((x) => x.id);

test('the three orders: recent activity, by name, unread first', () => {
  expect(names(sortChannels([a, b, c], 'recent', title))).toEqual(['b', 'c', 'a']);
  expect(names(sortChannels([c, b, a], 'alphabetical', title))).toEqual(['a', 'b', 'c']);
  expect(names(sortChannels([c, a, b], 'unread', title))).toEqual(['b', 'a', 'c']);
});

test('a placed conversation is listed in its section only, archived channels nowhere', () => {
  let sections = moveTo(defaultSections, 'c', 'favorites');
  sections = addSection(sections, 'Work');
  const work = sections[1];
  if (!work) throw new Error('no section');
  sections = moveTo(sections, 'dm', sectionKey(work));
  const out = arrange(sections, [a, b, c, dm, old], title);
  expect(out.map((x) => [x.key, names(x.channels)])).toEqual([
    ['favorites', ['c']],
    ['custom', ['dm']],
    ['channels', ['a', 'b']],
    ['direct', []],
  ]);
  // Back to channels is placed nowhere else, and leaves the favorites.
  const back = moveTo(sections, 'c', 'channels');
  expect(arrange(back, [c], title)[2]?.channels).toEqual([c]);
  expect(back[0]?.channelIds).toEqual([]);
  expect(removeSection(sections, 'custom').map((s) => s.kind)).toEqual([
    'favorites',
    'channels',
    'direct',
  ]);
});

test('sections move by a step or to where they are dropped, within the list', () => {
  const kinds = (s: typeof defaultSections) => s.map((x) => x.kind);
  expect(kinds(moveSection(defaultSections, 'direct', -1))).toEqual([
    'favorites',
    'direct',
    'channels',
  ]);
  expect(kinds(moveSection(defaultSections, 'favorites', -1))).toEqual(kinds(defaultSections));
  expect(kinds(placeSection(defaultSections, 'favorites', 9))).toEqual([
    'channels',
    'direct',
    'favorites',
  ]);
});

test('Alt+Up and Down step through what is shown, Alt+Shift through the unread', () => {
  const sections = defaultSections.map((s) =>
    s.kind === 'direct' ? { ...s, collapsed: true } : s,
  );
  const order = shownOrder(arrange(sections, [a, b, c, dm], title), 'a');
  expect(names(order)).toEqual(['a', 'b', 'c']);
  expect(stepFrom(order, 'a', 1, false)?.id).toBe('b');
  expect(stepFrom(order, 'a', -1, false)?.id).toBe('c');
  expect(stepFrom(order, 'c', 1, true)?.id).toBe('b');
  expect(stepFrom(order, undefined, 1, false)?.id).toBe('a');
  expect(stepFrom(order, 'b', 1, true)).toBeUndefined();
  // The open conversation of a collapsed section stays in the order.
  expect(names(shownOrder(arrange(sections, [a, dm], title), 'dm'))).toEqual(['a', 'dm']);
});

test('the unread section takes the unread conversations, a muted one only with a mention', () => {
  const quiet = channel('quiet', { unread: true });
  const called = channel('called', { unread: true, mentionCount: 1 });
  const arranged = arrange(defaultSections, [a, b, c, quiet, called], title);
  const muted = new Set(['quiet', 'called']);
  const [first, ...rest] = withUnreads(arranged, muted, undefined);
  expect(first?.unreads).toBe(true);
  expect(names(first?.channels ?? [])).toEqual(['b', 'called']);
  expect(rest.flatMap((x) => names(x.channels))).toEqual(['a', 'c', 'quiet']);
  // The open one, unread as it opened, stays while it is read; without
  // unread ones there is no section.
  expect(
    names(withUnreads(arrange(defaultSections, [a], title), muted, 'a')[0]?.channels ?? []),
  ).toEqual(['a']);
  expect(
    withUnreads(arrange(defaultSections, [a, c], title), muted, undefined).some((x) => x.unreads),
  ).toBe(false);
});

test('only a conversation unread as it opened stays in Unreads while it is read', () => {
  const none = new Set<string>();
  const unread = channel('u', { unread: true });
  let opened = openedNow({ id: undefined, unread: false }, 'u', [a, unread], none);
  expect(opened).toEqual({ id: 'u', unread: true });
  // Reading it keeps what it was as it opened.
  opened = openedNow(opened, 'u', [a, channel('u')], none);
  expect(opened.unread).toBe(true);
  expect(openedNow(opened, 'a', [a, channel('u')], none)).toEqual({ id: 'a', unread: false });
  // Not listed yet: decided once the list has it.
  expect(openedNow(opened, 'later', [a], none)).toBe(opened);
});

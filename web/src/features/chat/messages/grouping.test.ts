// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { dayLabel, rowsOf } from './grouping';
import type { Message } from '../queries';

const message = (id: string, authorId: string, createdAt: string, deleted = false): Message => ({
  id,
  channelId: 'c',
  authorId,
  authorKind: 'person',
  createdAt,
  deleted,
  markdown: deleted ? '' : id,
  replyCount: 0,
  attachments: [],
  reactions: [],
  saved: false,
});

// The test strings without a zone are the device's time.
const local = Intl.DateTimeFormat().resolvedOptions().timeZone;

test('messages group by author and time, and a new day gets a separator', () => {
  const rows = rowsOf(
    [
      message('a', 'ada', '2026-11-26T09:00:00'),
      message('b', 'ada', '2026-11-26T09:04:00'),
      message('c', 'ada', '2026-11-26T09:20:00'),
      message('d', 'bob', '2026-11-26T09:21:00'),
      message('e', 'bob', '2026-11-27T09:00:00'),
    ],
    local,
  );
  expect(rows.map((r) => (r.kind === 'day' ? 'day' : `${r.key}${r.continued ? '+' : ''}`))).toEqual(
    ['day', 'a', 'b+', 'c', 'd', 'day', 'e'],
  );
});

test('a deleted message ends its group', () => {
  const rows = rowsOf(
    [message('a', 'ada', '2026-11-26T09:00:00', true), message('b', 'ada', '2026-11-26T09:01:00')],
    local,
  );
  expect(rows.at(-1)).toMatchObject({ kind: 'message', continued: false });
});

test('a webhook groups only under one name and emoji', () => {
  const as = (id: string, name: string, emoji?: string): Message => ({
    ...message(id, 'hook', '2026-11-26T09:00:00'),
    persona: { name, ...(emoji ? { emoji } : {}) },
  });
  const rows = rowsOf(
    [
      as('a', 'Release train', '🚂'),
      as('b', 'Release train', '🚂'),
      as('c', 'Nightly build', '🚂'),
      as('d', 'Nightly build'),
    ],
    local,
  );
  expect(rows.flatMap((r) => (r.kind === 'message' ? [r.continued] : []))).toEqual([
    false,
    true,
    false,
    false,
  ]);
});

test('days read as today, yesterday or a date', () => {
  const now = new Date('2026-11-27T12:00:00');
  const words = { today: 'Today', yesterday: 'Yesterday' };
  expect(
    dayLabel(new Date('2026-11-27T08:00:00'), now, { language: 'en', timeZone: local }, words),
  ).toBe('Today');
  expect(
    dayLabel(new Date('2026-11-26T23:00:00'), now, { language: 'en', timeZone: local }, words),
  ).toBe('Yesterday');
  expect(
    dayLabel(new Date('2026-11-20T08:00:00'), now, { language: 'en', timeZone: local }, words),
  ).toBe('Friday, November 20');
  expect(
    dayLabel(new Date('2025-11-20T08:00:00'), now, { language: 'en', timeZone: local }, words),
  ).toBe('Thursday, November 20, 2025');
});

test('days and labels follow the workspace time zone', () => {
  const words = { today: 'Today', yesterday: 'Yesterday' };
  const now = new Date('2026-11-27T12:00:00Z');
  // 23:30 UTC on the 26th is already the 27th in Vienna.
  expect(
    dayLabel(
      new Date('2026-11-26T23:30:00Z'),
      now,
      { language: 'en', timeZone: 'Europe/Vienna' },
      words,
    ),
  ).toBe('Today');
  expect(
    dayLabel(new Date('2026-11-26T23:30:00Z'), now, { language: 'en', timeZone: 'UTC' }, words),
  ).toBe('Yesterday');
});

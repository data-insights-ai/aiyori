// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The device's tally of a sealed poll and the ballots it drops: not from
// the voter the server lists it under, of another poll, a repeated
// ciphertext, no valid choice; the ballots it cannot open count apart.
import type { Listed } from './tally';
import { dropOf, tally } from './tally';

const poll = { id: 'poll-1', options: 3, multiple: false };

function row(
  userId: string,
  choice: string[],
  over: { sender?: string; verified?: boolean; pollId?: string; at?: number; ct?: string } = {},
): Listed {
  return {
    userId,
    ciphertext: over.ct ?? `ct-${userId}-${choice.join()}`,
    opened: {
      state: 'open',
      sender: { userId: over.sender ?? userId, deviceId: 'd', verified: over.verified ?? true },
      ballot: { v: 1, kind: 'ballot', pollId: over.pollId ?? poll.id, choice, at: over.at ?? 1 },
    },
  };
}

const unopened = (userId: string): Listed => ({
  userId,
  ciphertext: `ct-${userId}`,
  opened: { state: 'unopened' },
});

test('ballots of the voters the server lists are tallied by option', () => {
  const got = tally(poll, [row('ada', ['2']), row('bob', ['2']), row('cy', ['1'])]);
  expect(got.votes).toEqual(
    new Map([
      ['2', 2],
      ['1', 1],
    ]),
  );
  expect(got.counted).toEqual([
    { userId: 'ada', choice: ['2'] },
    { userId: 'bob', choice: ['2'] },
    { userId: 'cy', choice: ['1'] },
  ]);
  expect(got).toMatchObject({ unopened: 0, dropped: 0 });
});

test('a ballot whose MLS sender is not its row’s voter is dropped', () => {
  // Mallory hands in Ada's ciphertext as hers: the group names Ada.
  const replay = row('mallory', ['1'], { sender: 'ada', ct: 'ct-ada' });
  expect(dropOf(poll, replay)).toBe('not its voter');
  const got = tally(poll, [row('ada', ['1'], { ct: 'ct-ada' }), replay]);
  expect(got.counted).toEqual([{ userId: 'ada', choice: ['1'] }]);
  expect(got.dropped).toBe(1);
});

test('a ballot from a device not trusted when it sealed it is dropped', () => {
  expect(dropOf(poll, row('ada', ['1'], { verified: false }))).toBe('not its voter');
});

test('a ballot naming another poll is dropped', () => {
  const other = row('ada', ['1'], { pollId: 'poll-2' });
  expect(dropOf(poll, other)).toBe('another poll');
  expect(tally(poll, [other])).toMatchObject({ dropped: 1, counted: [] });
});

test('a ciphertext listed again counts once', () => {
  const got = tally(poll, [row('ada', ['1'], { ct: 'same' }), row('ada', ['1'], { ct: 'same' })]);
  expect(got.counted).toHaveLength(1);
  expect(got.votes.get('1')).toBe(1);
  expect(got.dropped).toBe(1);
});

test('of two ballots of one voter the one sealed later counts', () => {
  const got = tally(poll, [row('ada', ['2'], { at: 9 }), row('ada', ['1'], { at: 3 })]);
  expect(got.counted).toEqual([{ userId: 'ada', choice: ['2'] }]);
  expect(got.dropped).toBe(1);
});

test.each([
  ['nothing chosen', [], poll],
  ['an option the poll lacks', ['4'], poll],
  ['no option value', ['x'], poll],
  ['a leading zero', ['01'], poll],
  ['two on a single choice', ['1', '2'], poll],
  ['one option twice', ['1', '1'], { ...poll, multiple: true }],
])('a ballot with %s is dropped', (_, choice, shape) => {
  expect(dropOf(shape, row('ada', choice))).toBe('no valid choice');
  expect(tally(shape, [row('ada', choice)])).toMatchObject({ dropped: 1, counted: [] });
});

test('several choices count on a multiple-choice poll', () => {
  const several = { ...poll, multiple: true };
  expect(tally(several, [row('ada', ['1', '3'])]).votes).toEqual(
    new Map([
      ['1', 1],
      ['3', 1],
    ]),
  );
});

test('bytes that are no ballot are dropped', () => {
  const none: Listed = {
    userId: 'ada',
    ciphertext: 'x',
    opened: {
      state: 'open',
      sender: { userId: 'ada', deviceId: 'd', verified: true },
      ballot: undefined,
    },
  };
  expect(dropOf(poll, none)).toBe('no ballot');
  expect(tally(poll, [none]).dropped).toBe(1);
});

test('ballots this device cannot open count apart, never as a choice', () => {
  const got = tally(poll, [unopened('ada'), unopened('bob'), row('cy', ['3'])]);
  expect(got).toMatchObject({ unopened: 2, dropped: 0 });
  expect(got.counted).toEqual([{ userId: 'cy', choice: ['3'] }]);
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The device's tally of a sealed poll across its ballots, once each passed
// admit (crypto/ballots/admit.test.ts holds every check of one ballot): a
// repeated ciphertext counts once, a voter's later ballot replaces the
// earlier, the dropped ones are counted, the ones it cannot open apart.
import type { Listed } from './tally';
import { tally } from './tally';

function row(userId: string, choice: string[], over: { at?: number; ct?: string } = {}): Listed {
  return {
    userId,
    ciphertext: over.ct ?? `ct-${userId}-${choice.join()}`,
    admitted: { state: 'counted', choice, at: over.at ?? 1 },
  };
}

const unopened = (userId: string): Listed => ({
  userId,
  ciphertext: `ct-${userId}`,
  admitted: { state: 'unopened' },
});

test('ballots of the voters the server lists are tallied by option', () => {
  const got = tally([row('ada', ['2']), row('bob', ['2']), row('cy', ['1', '3'])]);
  expect(got.votes).toEqual(
    new Map([
      ['2', 2],
      ['1', 1],
      ['3', 1],
    ]),
  );
  expect(got.counted).toEqual([
    { userId: 'ada', choice: ['2'] },
    { userId: 'bob', choice: ['2'] },
    { userId: 'cy', choice: ['1', '3'] },
  ]);
  expect(got).toMatchObject({ unopened: 0, dropped: 0 });
});

test('a ballot admit dropped counts as dropped, never as a choice', () => {
  const replay: Listed = {
    userId: 'mallory',
    ciphertext: 'ct-ada',
    admitted: { state: 'dropped', why: 'not its voter' },
  };
  const got = tally([row('ada', ['1'], { ct: 'ct-ada' }), replay]);
  expect(got.counted).toEqual([{ userId: 'ada', choice: ['1'] }]);
  expect(got.dropped).toBe(1);
});

test('a ciphertext listed again counts once', () => {
  const got = tally([row('ada', ['1'], { ct: 'same' }), row('ada', ['1'], { ct: 'same' })]);
  expect(got.counted).toHaveLength(1);
  expect(got.votes.get('1')).toBe(1);
  expect(got.dropped).toBe(1);
});

test('of two ballots of one voter the one sealed later counts', () => {
  const got = tally([row('ada', ['2'], { at: 9 }), row('ada', ['1'], { at: 3 })]);
  expect(got.counted).toEqual([{ userId: 'ada', choice: ['2'] }]);
  expect(got.dropped).toBe(1);
});

test('ballots this device cannot open count apart, never as a choice', () => {
  const got = tally([unopened('ada'), unopened('bob'), row('cy', ['3'])]);
  expect(got).toMatchObject({ unopened: 2, dropped: 0 });
  expect(got.counted).toEqual([{ userId: 'cy', choice: ['3'] }]);
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isForgotten, markForgotten, seenSignedIn, signedOutOf } from './forgottenDevice';

const start = new Date('2026-12-12T09:00:00Z').getTime();

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
  vi.setSystemTime(start);
});

afterEach(() => {
  vi.useRealTimers();
});

test('a running sign-out keeps the mark for a minute, then counts as one whose tab closed', () => {
  markForgotten('ada', start);
  vi.setSystemTime(start + 59_000);
  expect(seenSignedIn('ada', Date.now())).toBe(false);
  expect(isForgotten('ada')).toBe(true);
  vi.setSystemTime(start + 61_000);
  expect(seenSignedIn('ada', Date.now())).toBe(true);
  expect(isForgotten('ada')).toBe(false);
});

test('a finished sign-out is taken back by an answer fetched after it, not before', () => {
  markForgotten('ada', start);
  vi.setSystemTime(start + 2_000);
  signedOutOf('ada');
  expect(seenSignedIn('ada', start + 1_000)).toBe(false);
  expect(isForgotten('ada')).toBe(true);
  vi.setSystemTime(start + 3_000);
  expect(seenSignedIn('ada', Date.now())).toBe(true);
  expect(isForgotten('ada')).toBe(false);
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { sendAt } from './delay';

const minute = 60_000;

test('a ballot goes between a minute and an hour after the vote', () => {
  const times = Array.from({ length: 500 }, () => sendAt(0, 24 * 60 * minute));
  expect(Math.min(...times)).toBeGreaterThanOrEqual(minute);
  expect(Math.max(...times)).toBeLessThanOrEqual(60 * minute);
  // Spread over the hour, not gathered at an end of it.
  expect(times.filter((t) => t > 30 * minute).length).toBeGreaterThan(150);
  expect(times.filter((t) => t < 30 * minute).length).toBeGreaterThan(150);
});

test('in a poll about to close it goes in the first half of what is left', () => {
  const times = Array.from({ length: 200 }, () => sendAt(1000, 1000 + 4 * minute));
  expect(Math.min(...times)).toBeGreaterThanOrEqual(1000 + minute / 2);
  expect(Math.max(...times)).toBeLessThanOrEqual(1000 + 2 * minute);
  expect(sendAt(5000, 1000)).toBe(5000);
});

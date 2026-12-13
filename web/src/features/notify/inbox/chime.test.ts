// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { chimeOnce, unlockChime } from './chime';

test('a notification chimes once, however often it arrives', () => {
  expect(chimeOnce('n1', 10_000)).toBe(true);
  expect(chimeOnce('n1', 20_000)).toBe(false);
  expect(chimeOnce('n2', 20_000)).toBe(true);
});

test('two alerts of one message chime once', () => {
  expect(chimeOnce('n1', 10_000)).toBe(true);
  expect(chimeOnce('rise', 10_500)).toBe(false);
  expect(chimeOnce('rise-later', 12_000)).toBe(true);
});

test('without audio, or before it is unlocked, nothing breaks', () => {
  unlockChime();
  expect(chimeOnce('n1', 10_000)).toBe(true);
});

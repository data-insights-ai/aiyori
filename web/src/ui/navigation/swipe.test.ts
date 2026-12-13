// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  backEdge,
  beginRowSwipe,
  followRowSwipe,
  isAcross,
  type Point,
  rowSwipeArmed,
  rowSwipeOffset,
  swipeThreshold,
} from './swipe';

/** The swipe after the finger went through `path` from `from`. */
function swiped(from: Point, ...path: Point[]) {
  const begun = beginRowSwipe(from);
  if (!begun) throw new Error('no swipe');
  return path.reduce(followRowSwipe, begun);
}

test('a row swipe never starts at the left screen edge, where the swipe back lives', () => {
  expect(beginRowSwipe({ x: backEdge, y: 100 })).toBeUndefined();
  expect(beginRowSwipe({ x: backEdge + 1, y: 100 })).toBeDefined();
});

test('the axis is decided once the finger moved beyond 10 px, and stays', () => {
  const from = { x: 100, y: 100 };
  expect(swiped(from, { x: 108, y: 102 }).axis).toBeUndefined();
  expect(swiped(from, { x: 120, y: 104 }).axis).toBe('x');
  // A mostly vertical or diagonal move scrolls.
  expect(swiped(from, { x: 102, y: 120 }).axis).toBe('y');
  expect(swiped(from, { x: 115, y: 112 }).axis).toBe('y');
  // Once a scroll, a later move across stays one.
  const scroll = swiped(from, { x: 100, y: 120 }, { x: 200, y: 120 });
  expect(scroll).toMatchObject({ axis: 'y', dx: 0 });
  expect(rowSwipeArmed(scroll)).toBe(false);
});

test('it follows to the right only and acts from the threshold on', () => {
  const from = { x: 100, y: 100 };
  expect(swiped(from, { x: 120, y: 100 }, { x: 60, y: 100 }).dx).toBe(0);
  expect(rowSwipeArmed(swiped(from, { x: 100 + swipeThreshold - 1, y: 100 }))).toBe(false);
  expect(rowSwipeArmed(swiped(from, { x: 100 + swipeThreshold, y: 100 }))).toBe(true);
  // Back below the threshold before letting go cancels it.
  expect(rowSwipeArmed(swiped(from, { x: 200, y: 100 }, { x: 130, y: 100 }))).toBe(false);
});

test('the row moves with resistance, less beyond the threshold', () => {
  expect(rowSwipeOffset(0)).toBe(0);
  expect(rowSwipeOffset(swipeThreshold)).toBe(48);
  expect(rowSwipeOffset(swipeThreshold + 40)).toBe(58);
});

test('across is at most half as far down as sideways, either way', () => {
  expect(isAcross(100, 49)).toBe(true);
  expect(isAcross(-100, 49)).toBe(true);
  expect(isAcross(100, 50)).toBe(false);
});

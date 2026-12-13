// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a finger's move on a touch screen means: the one place that tells
// a swipe across from a scroll, for the swipe back from the screen's edge,
// a row's swipe in a list and a message's swipe to reply.

/** A finger's place, in CSS pixels from the viewport's top left. */
export interface Point {
  x: number;
  y: number;
}

/** How close to the left screen edge a touch starts the swipe back, as
 * Safari's own gesture; a row's swipe never starts there. */
export const backEdge = 24;

/** How far a finger moves before its direction counts (px): a long press
 * gives way there, and a swipe or a scroll begins. */
export const slack = 10;

/** Whether a move is across rather than down: at most half as far
 * vertically as sideways. A diagonal is a scroll. */
export function isAcross(dx: number, dy: number): boolean {
  return Math.abs(dy) < Math.abs(dx) / 2;
}

/** How far right a row's swipe goes before it acts (px). */
export const swipeThreshold = 64;

/** A row's swipe to the right while the finger is down: where it began,
 * the axis once decided, and how far right it went. */
export interface RowSwipe {
  start: Point;
  axis: 'x' | 'y' | undefined;
  dx: number;
}

/** A row's swipe from a touch at `at`, or none from the left screen edge,
 * where the swipe back starts. */
export function beginRowSwipe(at: Point): RowSwipe | undefined {
  return at.x <= backEdge ? undefined : { start: at, axis: undefined, dx: 0 };
}

/** The swipe after the finger moved to `at`: the axis is decided once it
 * moved beyond `slack` and stays; across, it follows to the right only. */
export function followRowSwipe(swipe: RowSwipe, at: Point): RowSwipe {
  const dx = at.x - swipe.start.x;
  const dy = at.y - swipe.start.y;
  const axis =
    swipe.axis ?? (Math.hypot(dx, dy) > slack ? (isAcross(dx, dy) ? 'x' : 'y') : undefined);
  return { ...swipe, axis, dx: axis === 'x' ? Math.max(0, dx) : 0 };
}

/** Whether the swipe reached its threshold: let go there, it acts. */
export function rowSwipeArmed(swipe: RowSwipe): boolean {
  return swipe.axis === 'x' && swipe.dx >= swipeThreshold;
}

/** How far the row moves for the finger's distance: three quarters of it
 * up to the threshold, a quarter beyond, so it pulls with resistance. */
export function rowSwipeOffset(dx: number): number {
  const before = Math.min(dx, swipeThreshold);
  return before * 0.75 + Math.max(0, dx - swipeThreshold) * 0.25;
}

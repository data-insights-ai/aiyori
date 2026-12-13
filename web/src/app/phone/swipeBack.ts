// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RouterHistory, useRouter } from '@tanstack/react-router';
import { useEffect } from 'react';

import { backEdge, isAcross } from '../../ui/navigation/swipe';
import { needsSwipeBack } from '../platform';

/** How far right a swipe back goes, in CSS pixels: as Safari's own gesture. */
const distance = 80;

/** How long after a swipe back a second step back counts as the same
 * swipe's (ms): the system's gesture lands once its animation ends. */
export const swipeSettle = 1000;

/** Whether a touch from `start` to `end` is a swipe back: from the left
 * edge, to the right, more across than down. */
export function isBackSwipe(
  start: { x: number; y: number },
  end: { x: number; y: number },
): boolean {
  const dx = end.x - start.x;
  return start.x <= backEdge && dx >= distance && isAcross(dx, end.y - start.y);
}

/** The history entry's place in the stack. */
function indexOf(history: RouterHistory): number {
  return history.location.state.__TSR_index;
}

/**
 * Follows swipes from the left edge on `history`: each goes back exactly
 * one entry. Where the system has a back gesture of its own (the Home
 * Screen app on newer iOS), the same swipe also goes back, so each swipe
 * went two levels up; a step the system took is kept, and a step past the
 * one the swipe began above is taken back. Returns the listeners' removal.
 */
export function followBackSwipes(history: RouterHistory, settle = swipeSettle): () => void {
  let start: { x: number; y: number; index: number } | undefined;
  let watch: (() => void) | undefined;
  const stopWatch = () => {
    watch?.();
    watch = undefined;
  };
  const down = (e: TouchEvent) => {
    const t = e.touches[0];
    start =
      e.touches.length === 1 && t
        ? { x: t.clientX, y: t.clientY, index: indexOf(history) }
        : undefined;
  };
  const up = (e: TouchEvent) => {
    const t = e.changedTouches[0];
    const from = start;
    start = undefined;
    if (!from || !t || !isBackSwipe(from, { x: t.clientX, y: t.clientY })) return;
    const target = from.index - 1;
    if (target < 0) return;
    stopWatch();
    const unsubscribe = history.subscribe(({ location }) => {
      const at = location.state.__TSR_index;
      if (at < target) history.go(target - at);
    });
    const timer = setTimeout(stopWatch, settle);
    watch = () => {
      unsubscribe();
      clearTimeout(timer);
    };
    // The system's gesture may already have gone back.
    if (indexOf(history) > target) history.back();
  };
  document.addEventListener('touchstart', down, { passive: true });
  document.addEventListener('touchend', up, { passive: true });
  return () => {
    stopWatch();
    document.removeEventListener('touchstart', down);
    document.removeEventListener('touchend', up);
  };
}

/** In the Home Screen app on iPhone and iPad, a swipe from the left edge
 * goes back one level, as Safari's does in the browser. */
export function useSwipeBack() {
  const router = useRouter();
  useEffect(() => {
    if (!needsSwipeBack()) return;
    return followBackSwipes(router.history);
  }, [router]);
}

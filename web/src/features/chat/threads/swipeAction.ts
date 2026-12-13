// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type TouchEvent, useState } from 'react';

import { isAcross } from '../../../ui/navigation/swipe';

/** How far across a row a swipe goes, in CSS pixels, before it counts. */
const distance = 60;

/**
 * A row's swipe on a touch screen, as Apple Mail's: to the left shows its
 * action at its end, to the right hides it again. The row's menu offers the
 * same action to the keyboard and the pointer.
 */
export function useSwipeAction() {
  const [shown, setShown] = useState(false);
  const [start, setStart] = useState<{ x: number; y: number }>();
  return {
    shown,
    row: {
      onTouchStart: (e: TouchEvent) => {
        const t = e.touches[0];
        setStart(e.touches.length === 1 && t ? { x: t.clientX, y: t.clientY } : undefined);
      },
      onTouchEnd: (e: TouchEvent) => {
        const t = e.changedTouches[0];
        if (!start || !t) return;
        const dx = t.clientX - start.x;
        const across = Math.abs(dx) >= distance && isAcross(dx, t.clientY - start.y);
        if (across) setShown(dx < 0);
        setStart(undefined);
      },
    },
  };
}

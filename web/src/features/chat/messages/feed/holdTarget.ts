// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RefObject, useEffect, useLayoutEffect, useRef } from 'react';

/** What the hook needs of the virtualizer. */
interface Scroller {
  getTotalSize: () => number;
  scrollToIndex: (index: number, options: { align: 'center' }) => void;
}

/** What the reader does to move on from a message jumped to. */
const readerInput = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const;

/**
 * Keeps the row at `index` in the middle of the frame once `hold` was
 * called (a jump to it), until the reader moves on. Rows measured after
 * the jump are taller or shorter than their estimate, and the feed keeps
 * its end where it was (it anchors there), which would carry the row out
 * of view; so whenever the rows change size it goes to the row again.
 */
export function useHoldTarget(
  frame: RefObject<HTMLElement | null>,
  scroller: Scroller,
  index: number,
) {
  const held = useRef(false);
  const total = scroller.getTotalSize();
  const shown = total > 0;
  useLayoutEffect(() => {
    if (held.current && index >= 0) scroller.scrollToIndex(index, { align: 'center' });
  }, [total, index, scroller]);
  useEffect(() => {
    const el = frame.current;
    if (!shown || !el) return;
    const release = () => {
      held.current = false;
    };
    for (const type of readerInput) el.addEventListener(type, release, { passive: true });
    return () => {
      for (const type of readerInput) el.removeEventListener(type, release);
    };
  }, [frame, shown]);
  return {
    hold: () => {
      held.current = true;
    },
  };
}

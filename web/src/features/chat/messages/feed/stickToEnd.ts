// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RefObject, useEffect, useLayoutEffect, useRef } from 'react';

/** Within this distance of the end (px) the reader is at the newest
 * message: the jump button hides, and a scroll that is not the reader's
 * own leaves the feed stuck to the end. */
export const endThreshold = 48;

/** What the hook needs of the virtualizer. */
interface Scroller {
  getTotalSize: () => number;
  scrollToEnd: () => void;
}

/** Keys that scroll the frame, or move focus, upwards. */
const upKeys = new Set(['PageUp', 'ArrowUp', 'Home']);
/** How far (px) a finger moves down before it counts as scrolling up. */
const touchSlop = 4;
/** Within this distance of the end (px) the reader is at the very end
 * again; a little room for fractional zoom. */
const holdGap = 3;

/**
 * Keeps the newest message in view while the reader is at it: whenever
 * `start` turns true (opening without a link, a link found lost or
 * cleared), whenever the rows change size or number, and whenever the
 * frame does. One scroll to the end is not enough: rows measured after
 * it, or a bar that mounts above the frame, leave the reader short of the
 * end, where nothing is followed any more.
 *
 * The reader lets go by scrolling up in any amount: the wheel, a finger
 * moving down, or an up key on the feed or an article (not in a text
 * field or picker inside it). A scroll that ends away from the end, as a
 * dragged scrollbar does, lets go too; reaching the very end, or `hold`
 * (the keyboard moving to the newest message), holds on again. The
 * virtualizer moves the position itself when it measures a row, so a
 * position that went up alone says nothing. While newer pages remain
 * (`follow` false: the pages start around a message), the end of what is
 * loaded is no newest message to hold on to.
 */
export function useStickToEnd(
  frame: RefObject<HTMLElement | null>,
  scroller: Scroller,
  { start, follow }: { start: boolean; follow: boolean },
) {
  const stuck = useRef(start);
  const total = scroller.getTotalSize();
  const shown = total > 0;

  useLayoutEffect(() => {
    stuck.current = start;
    if (start && shown) scroller.scrollToEnd();
  }, [start, shown, scroller]);
  useLayoutEffect(() => {
    if (stuck.current && follow && total > 0) scroller.scrollToEnd();
  }, [total, follow, scroller]);
  useFrameResize(frame, shown, () => {
    if (stuck.current && follow) scroller.scrollToEnd();
  });
  useReaderScrollsUp(frame, shown, () => {
    stuck.current = false;
  });

  return {
    /** The frame's scroll handler: holds on or lets go by where it stands. */
    onScroll: () => {
      const el = frame.current;
      if (!el) return;
      // The virtualizer's total, not scrollHeight: when it moves the position
      // for a row just measured, the sizer has not changed size yet.
      const gap = scroller.getTotalSize() - el.scrollTop - el.clientHeight;
      if (gap <= holdGap) stuck.current = true;
      else if (gap > endThreshold) stuck.current = false;
    },
    /** Holds on to the end from now, as when the keyboard moves there. */
    hold: () => {
      stuck.current = true;
    },
    /** Goes to the end and holds on to it. */
    follow: () => {
      stuck.current = true;
      scroller.scrollToEnd();
    },
  };
}

/** Calls onResize when the frame's height changes, not on every report. */
function useFrameResize(
  frame: RefObject<HTMLElement | null>,
  shown: boolean,
  onResize: () => void,
) {
  const latest = useRef(onResize);
  useLayoutEffect(() => {
    latest.current = onResize;
  });
  useEffect(() => {
    const el = frame.current;
    if (!shown || !el) return;
    let height = el.offsetHeight;
    const observer = new ResizeObserver(() => {
      if (el.offsetHeight === height) return;
      height = el.offsetHeight;
      latest.current();
    });
    observer.observe(el);
    return () => {
      observer.disconnect();
    };
  }, [frame, shown]);
}

/** Calls onUp when the reader scrolls the frame upwards, by any amount. */
function useReaderScrollsUp(
  frame: RefObject<HTMLElement | null>,
  shown: boolean,
  onUp: () => void,
) {
  const latest = useRef(onUp);
  useLayoutEffect(() => {
    latest.current = onUp;
  });
  useEffect(() => {
    const el = frame.current;
    if (!shown || !el) return;
    const up = () => {
      latest.current();
    };
    const wheel = (event: WheelEvent) => {
      if (event.deltaY < 0) up();
    };
    const key = (event: KeyboardEvent) => {
      const on = event.target === el || (event.target as Element | null)?.tagName === 'ARTICLE';
      if (on && !event.defaultPrevented && upKeys.has(event.key)) up();
    };
    // A finger moving down scrolls up; a tap's wobble or a bounce does not.
    let fromY: number | undefined;
    const touchStart = (event: TouchEvent) => {
      fromY = event.touches[0]?.clientY;
    };
    const touchMove = (event: TouchEvent) => {
      const y = event.touches[0]?.clientY;
      if (fromY !== undefined && y !== undefined && y - fromY > touchSlop) up();
    };
    el.addEventListener('wheel', wheel, { passive: true });
    el.addEventListener('touchstart', touchStart, { passive: true });
    el.addEventListener('touchmove', touchMove, { passive: true });
    el.addEventListener('keydown', key);
    return () => {
      el.removeEventListener('wheel', wheel);
      el.removeEventListener('touchstart', touchStart);
      el.removeEventListener('touchmove', touchMove);
      el.removeEventListener('keydown', key);
    };
  }, [frame, shown]);
}

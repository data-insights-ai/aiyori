// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RefObject, useEffect, useLayoutEffect, useRef } from 'react';

import { endThreshold } from './stickToEnd';

/** What the hook needs of the virtualizer. */
interface Scroller {
  getTotalSize: () => number;
  scrollToIndex: (index: number, options: { align: 'auto' | 'center' }) => void;
}

/** What the reader does to move on from a message jumped to. */
const readerInput = ['wheel', 'touchstart', 'keydown', 'pointerdown'] as const;

/** The rows below the message jumped to, and what the jump does. */
interface Below {
  /** The last row's key. */
  newest: string | undefined;
  /** Whether that is the newest message: no newer page is left to load. */
  whole: boolean;
  /** What holds on to the end (useStickToEnd): from now, when a new message
   * came while the reader was there, or by where the frame stands, when the
   * reader moved on. */
  stick: { follow: () => void; onScroll: () => void };
  focus: (key: string) => void;
}

/**
 * Brings the linked message `key` to the middle of the frame and focuses
 * it, once, when it is among the rows (`useMessageTarget` loads the pages
 * up to it), and keeps it there until the reader moves on. Rows measured
 * after the jump are taller or shorter than their estimate, and the feed
 * keeps its end where it was (it anchors there), which would carry the row
 * out of view; so whenever the rows change size it goes to the row again. A
 * new message ends it: who opened the newest one from its notification
 * reads on, so a feed that showed its end follows it. A newer page that
 * loads is no such message.
 */
export function useJumpTo(
  frame: RefObject<HTMLElement | null>,
  scroller: Scroller,
  { key, index }: { key: string | undefined; index: number },
  below: Below,
) {
  const done = useRef<string>(undefined);
  // The rows as they were last, while the jump holds.
  const held = useRef<{ newest: string | undefined; whole: boolean; total: number }>(undefined);
  const latest = useRef(below);
  useLayoutEffect(() => {
    latest.current = below;
  });
  const { newest, whole } = below;
  const total = scroller.getTotalSize();
  const shown = total > 0;
  useLayoutEffect(() => {
    const was = held.current;
    if (!was || index < 0) return;
    if (was.whole && was.newest !== newest) {
      held.current = undefined;
      const el = frame.current;
      if (el && was.total - el.scrollTop - el.clientHeight <= endThreshold)
        latest.current.stick.follow();
      return;
    }
    held.current = { newest, whole, total };
    scroller.scrollToIndex(index, { align: 'center' });
  }, [total, index, newest, whole, scroller, frame]);
  useEffect(() => {
    const el = frame.current;
    if (!shown || !el) return;
    const release = () => {
      if (!held.current) return;
      held.current = undefined;
      latest.current.stick.onScroll();
    };
    // Before the feed's own listeners, which let go of the end on the way up.
    const options = { passive: true, capture: true };
    for (const type of readerInput) el.addEventListener(type, release, options);
    return () => {
      for (const type of readerInput) el.removeEventListener(type, release, options);
    };
  }, [frame, shown]);
  useEffect(() => {
    if (key === undefined || done.current === key || index < 0) return;
    done.current = key;
    held.current = { newest, whole, total };
    scroller.scrollToIndex(index, { align: 'center' });
    // A jump that moves nothing sends no scroll to say the end is in view.
    if (whole) latest.current.stick.onScroll();
    latest.current.focus(key);
  }, [key, index, newest, whole, total, scroller]);
  return {
    /** Takes the feed to another row: the message is held no longer. */
    scrollTo: (to: number, align: 'auto' | 'center') => {
      held.current = undefined;
      scroller.scrollToIndex(to, { align });
    },
  };
}

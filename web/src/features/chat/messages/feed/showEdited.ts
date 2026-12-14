// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useRef } from 'react';

/** What the hook needs of the virtualizer. */
interface Scroller {
  scrollToIndex: (index: number, options: { align: 'start' }) => void;
}

/**
 * Shows the message being edited from its first line once the on-screen
 * keyboard comes in for it, once per edit, after the design system's own
 * scroll to the field a frame earlier. The keyboard shortens the editor
 * (styles.css), and the virtualizer measures the shorter message only a
 * frame later; on iOS it then holds that correction until the touch that
 * started the edit has ended, and keeps the feed's end where it was. A
 * position written to the frame in between would be moved again by it,
 * Save and Cancel under the keyboard, so the virtualizer scrolls itself:
 * its scroll lands on the message as measured.
 */
export function useShowEdited(
  scroller: Scroller,
  key: string | undefined,
  index: number,
  keyboard: boolean,
) {
  const shown = useRef<string>(undefined);
  useEffect(() => {
    if (key === undefined) shown.current = undefined;
    if (key === undefined || !keyboard || index < 0 || shown.current === key) return;
    const frame = requestAnimationFrame(() => {
      shown.current = key;
      scroller.scrollToIndex(index, { align: 'start' });
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [scroller, key, index, keyboard]);
}

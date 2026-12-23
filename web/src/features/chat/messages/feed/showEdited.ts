// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useKeyboardInset } from '@data-insights-ai/ui';
import { useCallback, useEffect, useRef } from 'react';

import { takeEditRequest, useEditRequest } from '../../actions';
import type { FeedRow } from './feedRows';

/** What the hooks need of the virtualizer. */
interface Scroller {
  scrollToIndex: (index: number, options: { align: 'start' | 'auto' }) => void;
}

// Only the virtualizer scrolls to the message being edited, never the
// frame directly. It measures a message a frame after it changes size (the
// editor coming in, the keyboard shortening it); on iOS it holds that
// correction until the touch that started the edit has ended, and it keeps
// the feed's end where it was. A position written to the frame in between
// is moved again by it: Save and Cancel ended under the keyboard. Its own
// scroll lands on the message as measured.

/** The feed's part in an edit: the scroll to its message, by the virtualizer
 * alone, and the function its edit form asks with (EditInView). */
export function useEdited(scroller: Scroller, key: string | undefined, index: number) {
  useShowEdited(scroller, key, index, useKeyboardInset().open);
  return useEditInView(scroller, index);
}

/**
 * Brings the message being edited into view when its edit form asks
 * (EditInView): a long one from its first line, else as little as it takes.
 * The same function for the whole feed, so the form asks once.
 */
export function useEditInView(scroller: Scroller, index: number) {
  const at = useRef(index);
  useEffect(() => {
    at.current = index;
  }, [index]);
  return useCallback(
    (long: boolean) => {
      if (at.current >= 0) scroller.scrollToIndex(at.current, { align: long ? 'start' : 'auto' });
    },
    [scroller],
  );
}

/**
 * Shows the message being edited from its first line once the on-screen
 * keyboard comes in for it, once per edit. In an animation frame after the
 * design system's own scroll to the field: usually the same frame, but it
 * queues its callback before it tells the hooks that use it, so ours runs
 * second.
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

/** Edits the message the composer at `place` asks for, once it is listed. */
export function useEditRequests(
  place: string | undefined,
  rows: FeedRow[],
  edit: (key: string) => void,
) {
  const request = useEditRequest(place);
  const listed = request !== undefined && rows.some((r) => r.key === request);
  useEffect(() => {
    if (place === undefined || request === undefined || !listed) return;
    takeEditRequest(place);
    edit(request);
  }, [place, request, listed, edit]);
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { defaultRangeExtractor, useVirtualizer } from '@tanstack/react-virtual';
import {
  type KeyboardEvent,
  type RefObject,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';

import { useKeptState } from '../../../../ui/keptState';
import { type FeedRow, nextIndex, withPinned } from './feedRows';
import { useHoldTarget } from './holdTarget';
import { useEdited } from './showEdited';
import { endThreshold, useStickToEnd } from './stickToEnd';

/** Within this distance of the top (px) older messages load by themselves,
 * and of the bottom newer ones, where the pages start around a message. */
const olderThreshold = 240;

export interface Older {
  has: boolean;
  loading: boolean;
  /** The last page asked for did not arrive: nothing loads by itself until
   * the reader tries again, so a failing server is not asked again and again. */
  failed: boolean;
  load: () => void;
  /** The mark above the oldest message once nothing is older. */
  beginning?: string;
}

/** The pages after the loaded ones, when they start around a message, and
 * the way back to the newest page. */
export interface Newer extends Older {
  toNewest: () => void;
}

/** The feed's fixed settings: rows estimated before they are measured, a
 * margin rendered beyond the view, held to the end. Rows are measured in
 * the frame after a resize: measured in the observer's callback, each
 * moves the rows after it at once, which the browser reports as a
 * ResizeObserver loop. */
const fixed = {
  estimateSize: () => 72,
  overscan: 8,
  anchorTo: 'end',
  useAnimationFrameWithResizeObserver: true,
} as const;

interface FeedOptions {
  target: string | undefined;
  older?: Older;
  newer?: Newer;
  watch?: string;
  /** The feed, by its composer's place: what is edited in it is kept. */
  place: string;
}

/**
 * The virtualized feed's state. TanStack Virtual anchors to the end: it
 * keeps the reader's place when older pages load above; `useStickToEnd`
 * keeps the newest message in view while the reader is there. Around it: which article
 * holds the feed's one tab stop, moving it by keyboard, jumping to a
 * linked message, how many messages arrived below the reader, and whether
 * the row `watch` names has been in view (the first unread message).
 */
export function useMessageFeed(
  frame: RefObject<HTMLDivElement | null>,
  rows: FeedRow[],
  options: FeedOptions,
) {
  const { target, older, newer, watch } = options;
  const [current, setCurrent] = useState<string>();
  // The message being edited stays rendered, so its focus lives on, and is
  // edited on when the person comes back to the feed (EditForm keeps the text).
  const [editing, setEditing] = useKeptState<string>(`editing:${options.place}`);
  const watched = useWatched(frame, rows, watch);
  const targetIndex = target === undefined ? -1 : rows.findIndex((r) => r.key === target);
  const currentIndex = indexOr(rows, current, targetIndex >= 0 ? targetIndex : rows.length - 1);
  const lastKey = rows.at(-1)?.key;
  const { atEnd, seen, reached } = useAtEnd(lastKey);
  // The virtualizer re-renders itself; the React Compiler memoizes none of it.
  // eslint-disable-next-line react-hooks/incompatible-library
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => frame.current,
    ...fixed,
    getItemKey: (i) => rows[i]?.key ?? i,
    scrollEndThreshold: endThreshold,
    rangeExtractor: (range) =>
      withPinned(defaultRangeExtractor(range), [currentIndex, indexOr(rows, editing, -1)]),
    onChange: (instance) => {
      reached(instance.isAtEnd(endThreshold));
      watched.check(instance);
    },
  });

  const focusing = useFocusAfterRender(frame);
  useLoadShortFeed(frame, virtualizer.getTotalSize(), older, newer);
  const stick = useStickToEnd(frame, virtualizer, {
    start: target === undefined,
    follow: !newer?.has,
  });
  const editInView = useEdited(virtualizer, editing, indexOr(rows, editing, -1));
  const held = useHoldTarget(frame, virtualizer, targetIndex);
  useJumpTo(target, targetIndex, (index) => {
    held.hold();
    virtualizer.scrollToIndex(index, { align: 'center' });
    focusing.next(target);
  });

  /** Moves to the row at index; `focus` false scrolls only (a tap on a
   * jump button: see movesFocus). */
  const moveTo = (index: number, align: 'auto' | 'center' = 'auto', focus = true) => {
    const key = rows[index]?.key;
    if (key === undefined) return;
    setCurrent(key);
    // Moving to the newest message holds on to the end again.
    if (index === rows.length - 1) stick.hold();
    virtualizer.scrollToIndex(index, { align });
    if (focus) focusing.next(key);
  };

  return {
    virtualizer,
    currentIndex,
    targetIndex,
    atEnd,
    watchedSeen: watched.seen,
    unseen: atEnd ? 0 : rows.length - 1 - indexOr(rows, seen, rows.length - 1),
    newest: lastKey,
    onScroll: () => {
      stick.onScroll();
      loadAtEdges(frame.current, older, newer);
      // The virtualizer reports only changes of its range or size.
      if (nearEnd(frame.current, virtualizer.getTotalSize())) reached(true);
      watched.check(virtualizer);
    },
    onKeyDown: keyHandler({ count: rows.length, currentIndex, older, newer }, moveTo),
    /** Focus anywhere in an article makes it the feed's tab stop, and keeps
     * it rendered while it scrolls out of view. */
    onFocusArticle: (key: string) => {
      if (key !== current) setCurrent(key);
    },
    editing,
    setEditing,
    editInView,
    jumpToNewest: useJumpToNewest(newer, rows, (focus) => {
      moveTo(rows.length - 1, 'auto', focus);
    }),
    /** Edits a message and brings it into view; the edit field takes the focus. */
    edit: (key: string) => {
      setEditing(key);
      virtualizer.scrollToIndex(indexOr(rows, key, 0), { align: 'center' });
    },
    /** Brings a message into view and, unless `focus` is false, focuses it. */
    show: (key: string, focus = true) => {
      moveTo(indexOr(rows, key, -1), 'center', focus);
    },
  };
}

/** Arrows, Page Up/Down, Home and End on an article move between
 * messages; past either end of what is loaded they load the next page. */
function keyHandler(
  at: { count: number; currentIndex: number; older?: Older | undefined; newer?: Older | undefined },
  moveTo: (index: number) => void,
) {
  return (event: KeyboardEvent<HTMLElement>) => {
    if (!(event.target instanceof HTMLElement) || event.target.tagName !== 'ARTICLE') return;
    const to = nextIndex(event.key, at.currentIndex, at.count);
    if (to === undefined) return;
    event.preventDefault();
    // Reaching the first or last message loaded, by key, loads the next
    // page, as scrolling near it does: there is no button.
    const edge = to === 0 ? at.older : to === at.count - 1 ? at.newer : undefined;
    if (ready(edge)) edge.load();
    moveTo(to);
  };
}

/** Whether a page past this edge may load by itself now. */
function ready(edge: Older | undefined): edge is Older {
  return edge !== undefined && edge.has && !edge.loading && !edge.failed;
}

/** Loads older pages near the top and newer ones near the bottom. */
function loadAtEdges(el: HTMLElement | null, older?: Older, newer?: Older) {
  if (!el) return;
  if (ready(older) && el.scrollTop < olderThreshold) older.load();
  const below = el.scrollHeight - el.scrollTop - el.clientHeight;
  if (ready(newer) && below < olderThreshold) newer.load();
}

/** A feed shorter than its frame cannot scroll, so no scroll asks for the
 * next page: once its rows are measured, the edges are checked as a
 * scroll would. */
function useLoadShortFeed(
  frame: RefObject<HTMLElement | null>,
  size: number,
  older: Older | undefined,
  newer: Older | undefined,
) {
  useEffect(() => {
    const el = frame.current;
    // A frame not laid out (height 0) has nothing to measure yet.
    if (el && el.clientHeight > 0 && el.scrollHeight <= el.clientHeight)
      loadAtEdges(el, older, newer);
  }, [frame, size, older, newer]);
}

/** The jump to the newest message; from pages around a message it starts
 * them at the newest again and moves there once that page is in. */
function useJumpToNewest(newer: Newer | undefined, rows: FeedRow[], go: (focus: boolean) => void) {
  const pending = useRef<boolean>(undefined);
  const latest = useRef(go);
  useLayoutEffect(() => {
    latest.current = go;
  });
  const atNewest = !newer?.has;
  useEffect(() => {
    const focus = pending.current;
    if (focus === undefined || !atNewest || rows.length === 0) return;
    pending.current = undefined;
    latest.current(focus);
  }, [atNewest, rows]);
  return (focus: boolean) => {
    if (atNewest) {
      go(focus);
      return;
    }
    pending.current = focus;
    newer.toNewest();
  };
}

function indexOr(rows: FeedRow[], key: string | undefined, fallback: number): number {
  if (key === undefined) return fallback;
  const i = rows.findIndex((r) => r.key === key);
  return i < 0 ? fallback : i;
}

/** Focuses an article by key once the virtualizer has rendered it. */
function useFocusAfterRender(frame: RefObject<HTMLDivElement | null>) {
  const pending = useRef<string | undefined>(undefined);
  useLayoutEffect(() => {
    const key = pending.current;
    if (key === undefined) return;
    const el = frame.current?.querySelector<HTMLElement>(`article[data-key="${CSS.escape(key)}"]`);
    if (!el) return;
    pending.current = undefined;
    el.focus({ preventScroll: true });
  });
  return {
    next: (key: string | undefined) => {
      pending.current = key;
    },
  };
}

/** Brings a linked message into view, once, when it is among the rows
 * (`useMessageTarget` loads the pages up to it). */
function useJumpTo(target: string | undefined, index: number, show: (index: number) => void) {
  const done = useRef<string | undefined>(undefined);
  const latest = useRef(show);
  useLayoutEffect(() => {
    latest.current = show;
  });
  useEffect(() => {
    if (target === undefined || done.current === target) return;
    if (index < 0) return;
    done.current = target;
    latest.current(index);
  }, [target, index]);
}

/** Whether the reader is at the end, and the newest row seen there. */
function useAtEnd(lastKey: string | undefined) {
  const [seen, setSeen] = useState<string>();
  const [atEnd, setAtEnd] = useState(true);
  return {
    atEnd,
    seen,
    reached: (end: boolean) => {
      setAtEnd(end);
      if (end) setSeen(lastKey);
    },
  };
}

/** Whether the frame is scrolled to within endThreshold of its end. */
function nearEnd(el: HTMLElement | null, total: number): boolean {
  return el !== null && total - el.scrollTop - el.clientHeight <= endThreshold;
}

/** Whether the row `watch` names has been in view. `check` looks a frame
 * after the virtualizer's change, where the reader is: the first ranges
 * come before the feed scrolls to where it opens, and are never painted.
 * It finds the row in that frame among the latest rows, as an older page
 * landing meanwhile moves every index. */
function useWatched(
  frame: RefObject<HTMLElement | null>,
  rows: FeedRow[],
  watch: string | undefined,
) {
  const [watched, setWatched] = useState<string>();
  const rowsRef = useRef(rows);
  useLayoutEffect(() => {
    rowsRef.current = rows;
  });
  return {
    seen: watch !== undefined && watched === watch,
    check: (instance: Parameters<typeof inView>[0]) => {
      if (watch === undefined || watched === watch) return;
      requestAnimationFrame(() => {
        const index = rowsRef.current.findIndex((r) => r.key === watch);
        if (inView(instance, frame.current, index) || shown(frame.current, watch)) {
          setWatched(watch);
        }
      });
    },
  };
}

/** Whether the row's article is rendered inside the frame's visible box,
 * as laid out now: the virtualizer's range can lag a scroll it did not
 * see (a jump, the feed held to its end), and then never comes back. */
function shown(el: HTMLElement | null, key: string): boolean {
  const row = el?.querySelector(`[data-key="${CSS.escape(key)}"]`);
  if (!el || !row) return false;
  const box = el.getBoundingClientRect();
  const at = row.getBoundingClientRect();
  return at.height > 0 && at.bottom > box.top && at.top < box.bottom;
}

/** Whether the row at index is in the part of the frame in view, by a
 * range worked out at the frame's real position. */
function inView(
  instance: { range: { startIndex: number; endIndex: number } | null; scrollOffset: number | null },
  el: HTMLElement | null,
  index: number,
) {
  const { range } = instance;
  if (!el || !range || index < 0) return false;
  if (Math.abs(el.scrollTop - (instance.scrollOffset ?? 0)) > 1) return false;
  return index >= range.startIndex && index <= range.endIndex;
}

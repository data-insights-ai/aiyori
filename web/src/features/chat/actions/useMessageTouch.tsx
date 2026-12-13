// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Reply } from 'lucide-react';
import { type MouseEvent, type TouchEvent, useRef } from 'react';

import {
  beginRowSwipe,
  followRowSwipe,
  type Point,
  type RowSwipe,
  rowSwipeArmed,
  rowSwipeOffset,
  slack,
  swipeThreshold,
} from '../../../ui/navigation/swipe';
import { useTouchLayout } from '../../../ui/media';
import { requestReply } from './messageActionQueries';
import './messageActions.css';

/**
 * A message's gestures on a touch screen (useMessageTouch): a long press
 * opens the action sheet (`setSheet`), a swipe to the right `reply`,
 * which its actions' "Reply in thread" runs too. On a touch screen that
 * reply opens the thread with its reply field focused, so the keyboard is
 * ready; at a desk
 * the thread focuses its heading. `onOpenThread` is absent where the
 * message has no thread of its own (inside one); then there is no reply
 * and no swipe. `arrow` is the swipe's arrow, for the message's start.
 */
export function useMessageGestures({
  id,
  onOpenThread,
  setSheet,
  enabled,
}: {
  id: string;
  onOpenThread: ((rootId: string) => void) | undefined;
  setSheet: (open: boolean) => void;
  enabled: boolean;
}) {
  const touch = useTouchLayout();
  const reply =
    onOpenThread &&
    ((rootId: string) => {
      if (touch) requestReply(rootId);
      onOpenThread(rootId);
    });
  const press = useMessageTouch({
    onLong: () => {
      setSheet(true);
    },
    onSwipe:
      reply &&
      (() => {
        reply(id);
      }),
    enabled: touch && enabled,
  });
  const arrow = touch && enabled && reply && (
    <span className="msg-swipe" aria-hidden>
      <Reply />
    </span>
  );
  return { press, reply, arrow };
}

/** How long a finger rests before it is a long press (ms), as iOS's. */
const hold = 500;
/** How far beside a mention's or a link's target in the text a tap may
 * land and still open it (px). */
const beside = 4;
/** The class a message has while a finger rests on it: no text selection
 * and no callout then (styles.css), only then, so its text stays
 * selectable for a tap and hold after the sheet. */
const pressing = 'is-pressing';

/**
 * A message by touch, as the phone chat apps do it. A long press runs
 * `onLong` (the action sheet) at once, with a short vibration where the
 * device has one; the tap that ends it is swallowed, so the link, mention
 * or button under the finger does not open too, and the browser's own menu
 * stays shut. A move or a scroll cancels the press. A tap is left to what
 * it lands on: a link, an image, a file, a reaction, a thread.
 *
 * A swipe to the right runs `onSwipe` (reply), when given: the message
 * follows the finger (useRowSwipe). It begins only once the finger moved
 * beyond the press's slack, so a press never becomes a swipe nor a swipe a
 * press.
 *
 * A tap opens a mention's card or a link in the text only when the finger
 * touched it: WebKit moves a tap to the nearest element that answers taps
 * (touch adjustment), so a tap on the words beside a mention opened the
 * person's card. Such a tap does nothing.
 */
function useMessageTouch({
  onLong,
  onSwipe,
  enabled,
}: {
  onLong: () => void;
  onSwipe?: (() => void) | undefined;
  enabled: boolean;
}) {
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const start = useRef<Point>(undefined);
  const held = useRef<Element>(undefined);
  const fired = useRef(false);
  const swipe = useRowSwipe(onSwipe);
  const cancel = () => {
    clearTimeout(timer.current);
    timer.current = undefined;
    held.current?.classList.remove(pressing);
    held.current = undefined;
  };
  if (!enabled) return {};
  return {
    onTouchStart: (event: TouchEvent<HTMLElement>) => {
      fired.current = false;
      start.current = undefined;
      cancel();
      const touch = event.touches[0];
      // One finger, on the message itself: the sheet's rows, inside it in
      // React's tree only (a portal), are pressed as they are.
      if (!touch || event.touches.length > 1) return;
      if (!event.currentTarget.contains(event.target as Node)) return;
      start.current = { x: touch.clientX, y: touch.clientY };
      swipe.begin(event, start.current);
      held.current = event.currentTarget;
      held.current.classList.add(pressing);
      timer.current = setTimeout(() => {
        timer.current = undefined;
        fired.current = true;
        swipe.drop();
        vibrate();
        onLong();
      }, hold);
    },
    onTouchMove: (event: TouchEvent<HTMLElement>) => {
      const touch = event.touches[0];
      if (!touch || !start.current) return;
      const at = { x: touch.clientX, y: touch.clientY };
      if (Math.hypot(at.x - start.current.x, at.y - start.current.y) > slack) cancel();
      swipe.move(event, at);
    },
    onTouchEnd: (event: TouchEvent<HTMLElement>) => {
      cancel();
      swipe.end(event);
      // The press opened the sheet; the tap it ends acts on nothing.
      if (fired.current) event.preventDefault();
    },
    onTouchCancel: (event: TouchEvent<HTMLElement>) => {
      cancel();
      swipe.end(event, false);
    },
    onClickCapture: (event: MouseEvent) => {
      const at = start.current;
      const pressed = fired.current;
      start.current = undefined;
      fired.current = false;
      // The sheet's clicks reach here too (a portal); only the message's own
      // are the finger's.
      if (!at || !event.currentTarget.contains(event.target as Node)) return;
      if (pressed || movedHere(event.target as Element, at)) {
        event.preventDefault();
        event.stopPropagation();
      }
    },
    onContextMenu: (event: MouseEvent) => {
      event.preventDefault();
    },
  };
}

/**
 * A message's swipe to the right (ui/navigation/swipe.ts decides it): the message
 * follows the finger with resistance, the reply arrow at its start fills
 * up to the threshold, where the device ticks once; let go beyond it,
 * `act` runs, before it the message springs back. It never starts from
 * the left screen edge (the swipe back's), in a block that scrolls
 * sideways (a code block's own swipe) or while text in it is selected
 * (the selection's handles are dragged). The row's style carries the
 * offset (`--swipe-x`, `--swipe-fill`), so a move renders nothing.
 */
function useRowSwipe(act: (() => void) | undefined) {
  const track = useRef<RowSwipe>(undefined);
  const armed = useRef(false);
  const drop = () => {
    track.current = undefined;
  };
  return {
    drop,
    begin: (event: TouchEvent<HTMLElement>, at: Point) => {
      armed.current = false;
      const row = event.currentTarget;
      row.classList.remove('is-settling');
      track.current =
        act && swipeable(row, event.target as Element) ? beginRowSwipe(at) : undefined;
    },
    move: (event: TouchEvent<HTMLElement>, at: Point) => {
      if (!track.current) return;
      const now = followRowSwipe(track.current, at);
      track.current = now.axis === 'y' ? undefined : now;
      if (now.axis !== 'x') return;
      const reached = rowSwipeArmed(now);
      if (reached && !armed.current) vibrate();
      armed.current ||= reached;
      show(event.currentTarget, now.dx, reached);
    },
    end: (event: TouchEvent<HTMLElement>, letGo = true) => {
      const done = track.current;
      drop();
      if (done?.axis !== 'x') return;
      settle(event.currentTarget);
      if (letGo && rowSwipeArmed(done)) act?.();
    },
  };
}

/** Whether a touch on `target` inside the message may swipe it. */
function swipeable(row: HTMLElement, target: Element): boolean {
  const selection = document.getSelection();
  if (selection && !selection.isCollapsed && row.contains(selection.anchorNode)) return false;
  for (let el: Element | null = target; el && el !== row; el = el.parentElement)
    if (el.scrollWidth > el.clientWidth && /(auto|scroll)/.test(getComputedStyle(el).overflowX))
      return false;
  return true;
}

/** The message moved by the finger's distance `dx`, its arrow filled. */
function show(row: HTMLElement, dx: number, armed: boolean) {
  row.classList.add('is-swiping');
  row.classList.toggle('is-armed', armed);
  row.style.setProperty('--swipe-x', `${String(rowSwipeOffset(dx))}px`);
  row.style.setProperty('--swipe-fill', String(Math.min(dx / swipeThreshold, 1)));
}

/** The message back in its place: it springs back (styles.css), at once
 * for readers who ask for reduced motion; the transform goes after. */
function settle(row: HTMLElement) {
  row.classList.remove('is-swiping', 'is-armed');
  row.style.setProperty('--swipe-x', '0px');
  row.style.setProperty('--swipe-fill', '0');
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  row.classList.add('is-settling');
  const back = (event: TransitionEvent) => {
    if (event.propertyName !== 'transform') return;
    row.classList.remove('is-settling');
    row.removeEventListener('transitionend', back);
  };
  row.addEventListener('transitionend', back);
}

/** A short tick where the device vibrates; Safari has no vibration. */
function vibrate() {
  (navigator as Partial<Pick<Navigator, 'vibrate'>>).vibrate?.(10);
}

/** Whether the tap was moved to a mention or link in the text that the
 * finger did not touch: outside its target, which on a touch screen
 * spreads around it (its ::after, styles.css). */
function movedHere(target: Element, at: Point): boolean {
  const control = target.closest('.md a, .md button');
  if (!control) return false;
  const box = control.getBoundingClientRect();
  const around = getComputedStyle(control, '::after');
  const x = Math.max(box.width, parseFloat(around.width) || 0) / 2 + beside;
  const y = Math.max(box.height, parseFloat(around.height) || 0) / 2 + beside;
  const middle = { x: box.left + box.width / 2, y: box.top + box.height / 2 };
  return Math.abs(at.x - middle.x) > x || Math.abs(at.y - middle.y) > y;
}

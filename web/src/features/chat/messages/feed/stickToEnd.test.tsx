// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { renderHook } from '@testing-library/react';

import { useStickToEnd } from './stickToEnd';

// jsdom has no layout: the frame's sizes are set by hand, and the
// ResizeObserver the hook creates hands its callback to the test.

let resized: () => void = () => undefined;
const original = globalThis.ResizeObserver;

beforeEach(() => {
  globalThis.ResizeObserver = class {
    constructor(callback: () => void) {
      resized = callback;
    }
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
});

afterEach(() => {
  globalThis.ResizeObserver = original;
});

/** A frame of the given height, its scroll position settable, and a
 * virtualizer whose rows are total px tall. */
function setup(start: boolean, height = 400) {
  const frame = document.createElement('div');
  let top = 0;
  let h = height;
  Object.defineProperty(frame, 'scrollTop', {
    get: () => top,
    set: (v: number) => {
      top = v;
    },
  });
  Object.defineProperty(frame, 'clientHeight', { get: () => h });
  Object.defineProperty(frame, 'offsetHeight', { get: () => h });
  const sizes = { total: 1000, start };
  const scrollToEnd = vi.fn(() => {
    top = sizes.total - h;
  });
  const scroller = { getTotalSize: () => sizes.total, scrollToEnd };
  const ref = { current: frame };
  const hook = renderHook(({ s }) => useStickToEnd(ref, scroller, { start: s, follow: true }), {
    initialProps: { s: start },
  });
  return {
    frame,
    scrollToEnd,
    top: () => top,
    resize: (to: number) => {
      h = to;
      resized();
    },
    grow: (to: number) => {
      sizes.total = to;
      hook.rerender({ s: sizes.start });
    },
    scroll: (to: number) => {
      top = to;
      hook.result.current.onScroll();
    },
    hold: () => {
      hook.result.current.hold();
    },
    setStart: (s: boolean) => {
      sizes.start = s;
      hook.rerender({ s });
    },
  };
}

test('the frame shrinking under a bar keeps the newest message in view', () => {
  const feed = setup(true);
  expect(feed.top()).toBe(600);
  feed.resize(363);
  expect(feed.top()).toBe(1000 - 363);
  // A report without a change of height scrolls nothing.
  feed.scrollToEnd.mockClear();
  feed.resize(363);
  expect(feed.scrollToEnd).not.toHaveBeenCalled();
});

test('a link found lost, or cleared, opens at the newest message', () => {
  const feed = setup(false);
  expect(feed.scrollToEnd).not.toHaveBeenCalled();
  feed.setStart(true);
  expect(feed.top()).toBe(600);
  feed.grow(1100);
  expect(feed.top()).toBe(700);
});

test('scrolling up by any amount lets go; the virtualizer moving the position does not', () => {
  const feed = setup(true);
  // The virtualizer moves the position for a row it measured: still stuck.
  feed.scroll(590);
  feed.grow(1100);
  expect(feed.top()).toBe(700);

  // The reader turns the wheel up a little, well within the end.
  feed.frame.dispatchEvent(new WheelEvent('wheel', { deltaY: -10 }));
  feed.scroll(690);
  feed.grow(1200);
  expect(feed.top()).toBe(690);

  // Back at the very end, it holds on again.
  feed.scroll(1200 - 400);
  feed.grow(1300);
  expect(feed.top()).toBe(900);
});

test('scrolling up with the keyboard lets go too', () => {
  const feed = setup(true);
  feed.frame.dispatchEvent(new KeyboardEvent('keydown', { key: 'PageUp' }));
  feed.grow(1100);
  expect(feed.top()).toBe(600);
});

test('keys in a text field inside the feed leave it stuck', () => {
  const feed = setup(true);
  const editor = document.createElement('textarea');
  feed.frame.append(editor);
  editor.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true }));
  feed.grow(1100);
  expect(feed.top()).toBe(700);
  // The same key on an article lets go.
  const article = document.createElement('article');
  feed.frame.append(article);
  article.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true }));
  feed.grow(1200);
  expect(feed.top()).toBe(700);
});

test('a finger lets go only when it moves down past the slop', () => {
  const feed = setup(true);
  const touch = (type: string, clientY: number) => {
    const event = new Event(type);
    Object.defineProperty(event, 'touches', { value: [{ clientY }] });
    feed.frame.dispatchEvent(event);
  };
  touch('touchstart', 100);
  touch('touchmove', 103);
  touch('touchmove', 97);
  feed.grow(1100);
  expect(feed.top()).toBe(700);
  touch('touchmove', 110);
  feed.grow(1200);
  expect(feed.top()).toBe(700);
});

test('the keyboard moving to the newest message holds on again', () => {
  const feed = setup(true);
  feed.frame.dispatchEvent(new KeyboardEvent('keydown', { key: 'Home' }));
  feed.scroll(0);
  feed.grow(1100);
  expect(feed.top()).toBe(0);
  feed.hold();
  feed.grow(1200);
  expect(feed.top()).toBe(800);
});

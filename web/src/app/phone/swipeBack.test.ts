// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createMemoryHistory, type RouterHistory } from '@tanstack/react-router';

import { followBackSwipes } from './swipeBack';

/** The phone's stack: the list, a channel and its thread on top. */
function stack(): RouterHistory {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  history.push('/channels/c');
  history.push('/channels/c?thread=t');
  return history;
}

function touch(type: 'touchstart' | 'touchend', x: number) {
  const event = new Event(type);
  const points = [{ clientX: x, clientY: 300 }];
  Object.defineProperty(event, type === 'touchstart' ? 'touches' : 'changedTouches', {
    value: points,
  });
  document.dispatchEvent(event);
}

const where = (history: RouterHistory) => history.location.pathname + history.location.search;

let stop: (() => void) | undefined;

afterEach(() => {
  stop?.();
  vi.useRealTimers();
});

test('a swipe from the edge in a thread goes back to its channel', () => {
  const history = stack();
  stop = followBackSwipes(history);
  touch('touchstart', 8);
  touch('touchend', 140);
  expect(where(history)).toBe('/channels/c');
});

test("a swipe the system already took back goes no further: the thread's channel", () => {
  const history = stack();
  stop = followBackSwipes(history);
  touch('touchstart', 8);
  history.back(); // the Home Screen app's own gesture
  touch('touchend', 140);
  expect(where(history)).toBe('/channels/c');
});

test("the system's step after the swipe's is taken back: still the thread's channel", () => {
  vi.useFakeTimers();
  const history = stack();
  stop = followBackSwipes(history, 50);
  touch('touchstart', 8);
  touch('touchend', 140);
  history.back(); // the system's gesture lands after the finger left
  expect(where(history)).toBe('/channels/c');
  vi.advanceTimersByTime(50);
  history.back(); // a later back is the person's own
  expect(where(history)).toBe('/');
});

test('a touch away from the edge goes nowhere', () => {
  const history = stack();
  stop = followBackSwipes(history);
  touch('touchstart', 60);
  touch('touchend', 200);
  expect(where(history)).toBe('/channels/c?thread=t');
});

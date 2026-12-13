// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createMemoryHistory } from '@tanstack/react-router';

import { followEntries, goUp } from './backStack';

let stop: (() => void) | undefined;

afterEach(() => {
  stop?.();
});

test('up from a thread opened in its channel is back to the channel: no new entry', () => {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  stop = followEntries(history);
  history.push('/channels/c');
  history.push('/channels/c?thread=t');
  expect(goUp(history, '/channels/c')).toBe(true);
  expect(history.location.href).toBe('/channels/c');
  expect(history.location.state.__TSR_index).toBe(1);
  // The thread is ahead, not below: a back now goes to the list.
  history.back();
  expect(history.location.href).toBe('/');
});

test('up from a thread opened by a link elsewhere is not back', () => {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  stop = followEntries(history);
  history.push('/activity');
  history.push('/channels/c?thread=t');
  expect(goUp(history, '/channels/c')).toBe(false);
  expect(history.location.href).toBe('/channels/c?thread=t');
});

test('entries replaced by a push are forgotten', () => {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  stop = followEntries(history);
  history.push('/settings');
  history.push('/settings/notifications');
  history.back();
  history.back();
  history.push('/activity');
  history.push('/settings/notifications');
  expect(goUp(history, '/settings')).toBe(false);
});

test('a history that is not followed is never gone back on', () => {
  const history = createMemoryHistory({ initialEntries: ['/', '/settings'] });
  expect(goUp(history, '/')).toBe(false);
});

test('an entry the router did not number is forgotten, not a crash', () => {
  const history = createMemoryHistory({ initialEntries: ['/'] });
  stop = followEntries(history);
  history.push('/channels/c');
  // As another script's pushState: no __TSR_index in its state.
  history.push('/channels/c?thread=t');
  Object.assign(history.location.state, { __TSR_index: undefined });
  expect(() => {
    history.notify({ type: 'PUSH' } as never);
  }).not.toThrow();
  expect(goUp(history, '/channels/c')).toBe(false);
});

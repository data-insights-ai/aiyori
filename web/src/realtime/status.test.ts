// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, focusManager } from '@tanstack/react-query';

import {
  connectFailed,
  connectionUp,
  failedConnectsBeforeDown,
  outageMark,
  outageSince,
  realtimeDown,
  refreshWhileRealtimeIsDown,
} from './status';

test('while realtime is down a return to the tab refetches; its return leaves that to each topic', () => {
  const queryClient = new QueryClient();
  const invalidate = vi.spyOn(queryClient, 'invalidateQueries');
  const stop = refreshWhileRealtimeIsDown(queryClient);
  const before = outageMark();
  for (let i = 1; i < failedConnectsBeforeDown; i++) connectFailed();
  focusManager.setFocused(true);
  expect(realtimeDown.get()).toBe(false);
  expect(invalidate).not.toHaveBeenCalled();

  connectFailed();
  expect(realtimeDown.get()).toBe(true);
  focusManager.setFocused(false);
  focusManager.setFocused(true);
  expect(invalidate).toHaveBeenCalledTimes(1);
  const during = outageMark();

  connectionUp();
  expect(realtimeDown.get()).toBe(false);
  expect(invalidate).toHaveBeenCalledTimes(1);
  // A topic asked for before or during the outage refetches once subscribed.
  expect(outageSince(before)).toBe(true);
  expect(outageSince(during)).toBe(true);
  expect(outageSince(outageMark())).toBe(false);
  stop();
  focusManager.setFocused(undefined);
});

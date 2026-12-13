// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { isRealtimeEvent } from './contract';

test('an event passes the boundary only in its shape; fields this build does not know pass', () => {
  expect(isRealtimeEvent({ type: 'message.posted', channelId: 'c', seq: 3, extra: true })).toBe(
    true,
  );
  expect(isRealtimeEvent({ type: 'presence.states', states: [] })).toBe(true);
  for (const wrong of [
    null,
    'message.posted',
    [],
    { channelId: 'c' },
    { type: 1 },
    { type: 'message.posted', channelId: 7 },
    { type: 'channel.advanced', seq: '3' },
    { type: 'presence.states', states: {} },
  ])
    expect(isRealtimeEvent(wrong)).toBe(false);
});

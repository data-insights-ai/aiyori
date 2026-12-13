// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { messageLink } from './place';

test('a message opens in its channel, a reply in its thread, both at the message', () => {
  expect(messageLink({ id: 'm1', channelId: 'c1' })).toEqual({
    to: '/channels/$channelId',
    params: { channelId: 'c1' },
    search: { message: 'm1' },
  });
  expect(messageLink({ id: 'r1', channelId: 'c1', threadRootId: 'm1' }).search).toEqual({
    thread: 'm1',
    message: 'r1',
  });
});

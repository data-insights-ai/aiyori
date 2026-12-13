// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { waitFor } from '@testing-library/react';

import { mockRealtime } from '../../../mocks/realtime';
import { server } from '../../../mocks/server';
import { SignedInTopics } from '../../../realtime/useTopic';
import { general, renderChat } from '../../chat/testing';
import { mockMessageFromBob } from '../../chat/mocks/fromBob';
import { mockAccounts } from '../../identity/mocks/identity';
import { StatisticsPanel } from '.';

test('the statistics refetch when someone posts while they are open', async () => {
  const ada = mockAccounts()[0]?.id ?? '';
  let reads = 0;
  const count = ({ request }: { request: Request }) => {
    if (new URL(request.url).pathname.endsWith('/workspace/statistics')) reads++;
  };
  server.events.on('request:start', count);
  onTestFinished(() => {
    server.events.removeListener('request:start', count);
  });
  renderChat(
    '/admin/statistics',
    [{ path: '/admin/statistics', component: StatisticsPanel }],
    () => (
      <>
        <SignedInTopics me={ada} />
        <Outlet />
      </>
    ),
  );
  await waitFor(() => {
    expect(reads).toBe(1);
    expect(mockRealtime.topics()).toContain(`user:${ada}`);
  });
  mockMessageFromBob(general, 'one more for the statistics');
  await waitFor(() => {
    expect(reads).toBe(2);
  });
});

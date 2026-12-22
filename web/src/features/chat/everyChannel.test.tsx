// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../app/queryClient';
import { resetIdentityMock } from '../identity/mocks/identity';
import { addChannel, me, state } from './mocks/chatState';
import { useMyChannels } from './queries';

test('a person in more conversations than a page holds has all of them', async () => {
  resetIdentityMock(true);
  for (let i = 0; i < 210; i++) addChannel(`project-${String(i)}`, me(), [me()]);
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const mine = renderHook(() => useMyChannels(), { wrapper });
  await waitFor(() => {
    expect(mine.result.current.data?.length).toBe(
      state.channels.filter((c) => state.members.get(c.id)?.has(me())).length,
    );
  });
  expect(mine.result.current.data?.length).toBeGreaterThan(200);
});

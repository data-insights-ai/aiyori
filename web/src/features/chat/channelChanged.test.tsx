// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../app/queryClient';
import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { state } from './mocks/chatState';
import { useChannel, usePostMessage } from './queries';
import { general } from './testing';

// A sent message's composer clears when its post settles; the refetch of
// the channel, which asks this browser's store too (encryptedHere), must
// not hold it back while the person types on.

test('a post settles before the channel it changed is read again', async () => {
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const channel = renderHook(() => useChannel(general), { wrapper });
  await waitFor(() => {
    expect(channel.result.current.data?.encrypted).toBe(false);
  });
  let release: () => void = () => undefined;
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  server.use(
    http.get('/channels/{channelId}', async ({ response }) => {
      await held;
      return response('default').json(
        { title: 'gone', status: 404, type: 'about:blank' },
        { status: 404 },
      );
    }),
  );
  const post = renderHook(() => usePostMessage(general), { wrapper });
  const sent = await post.result.current.mutateAsync({ markdown: 'see you at noon' });
  expect(sent.id).toBe(state.messages.at(-1)?.id);
  release();
});

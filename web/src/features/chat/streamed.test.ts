// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient } from '@tanstack/react-query';
import { HttpResponse, http as mswHttp } from 'msw';

import type { components } from '../../api/schema.gen';
import { server } from '../../mocks/server';
import { chatKeys, refetchStreamed } from './queries';

type Message = components['schemas']['Message'];

const channelId = '0193a5d0-0000-7000-9000-0000000000c1';
const answer: Message = {
  id: '0193a5d0-0000-7000-9000-0000000000c2',
  channelId,
  authorId: '0193a5d0-0000-7000-8000-0000000000e2',
  authorKind: 'assistant',
  createdAt: '2026-11-27T09:00:00Z',
  deleted: false,
  markdown: '',
  replyCount: 0,
  attachments: [],
  reactions: [],
  saved: false,
  answer: { state: 'writing', steps: [] },
};

// Two flushes of one answer whose responses come back in reverse order:
// the newer one wins, and the older, aborted, writes nothing.
test('a streamed answer keeps the newest text when responses come out of order', async () => {
  const queryClient = new QueryClient();
  queryClient.setQueryData(chatKeys.messages(channelId), {
    pages: [{ items: [answer] }],
    pageParams: [undefined],
  });
  let releaseFirst = () => {};
  const firstHeld = new Promise<void>((resolve) => {
    releaseFirst = resolve;
  });
  let calls = 0;
  server.use(
    mswHttp.get('*/api/v1/messages/:messageId', async () => {
      calls += 1;
      if (calls === 1) {
        await firstHeld;
        return HttpResponse.json({ ...answer, markdown: 'Hel' });
      }
      return HttpResponse.json({ ...answer, markdown: 'Hello there.', answer: { state: 'done' } });
    }),
  );
  const first = refetchStreamed(queryClient, channelId, answer.id);
  await vi.waitFor(() => {
    expect(calls).toBe(1);
  });
  await refetchStreamed(queryClient, channelId, answer.id);
  releaseFirst();
  await first;
  const pages = queryClient.getQueryData<{ pages: { items: Message[] }[] }>(
    chatKeys.messages(channelId),
  );
  expect(calls).toBe(2);
  expect(pages?.pages[0]?.items[0]).toMatchObject({
    markdown: 'Hello there.',
    answer: { state: 'done' },
  });
});

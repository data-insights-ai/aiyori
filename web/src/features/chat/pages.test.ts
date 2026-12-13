// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { InfiniteQueryObserver, QueryClient } from '@tanstack/react-query';

import {
  bothWays,
  type MessagePage,
  type MessagePages,
  openPagesAt,
  type PageParam,
} from './pages';

/** A page by its name, held until release is called. */
function held(name: string) {
  let release = () => {};
  const page = new Promise<MessagePage>((resolve) => {
    release = () => {
      resolve({ items: [{ id: name }] } as MessagePage);
    };
  });
  return { page, release };
}

/** A list's query whose newest pages wait to be released, and what it was
 * asked (null for the newest page). */
async function list(queryClient: QueryClient, key: string[]) {
  const newest: ReturnType<typeof held>[] = [];
  const asked: (string | null)[] = [];
  const observer = new InfiniteQueryObserver(queryClient, {
    queryKey: key,
    ...bothWays,
    queryFn: ({ pageParam }: { pageParam: PageParam }) => {
      asked.push(pageParam === undefined ? null : JSON.stringify(pageParam));
      if (pageParam !== undefined)
        return Promise.resolve({ items: [{ id: JSON.stringify(pageParam) }] } as MessagePage);
      const h = held('newest');
      newest.push(h);
      return h.page;
    },
  });
  const unsubscribe = observer.subscribe(() => {});
  newest[0]?.release();
  await vi.waitFor(() => {
    expect(observer.getCurrentResult().data?.pages).toHaveLength(1);
  });
  return { newest, asked, unsubscribe };
}

// A refetch of the list that starts while the pages around a message
// load (an event about the thread, under load) must not land after them:
// it would put the newest page back, and the link would never reach its
// message. Nor may the update it was for be lost: the list refetches,
// from the pages around the message.
test('a refetch started while the pages open around a message does not replace them and runs again from them', async () => {
  const queryClient = new QueryClient();
  const key = ['chat', 'replies', 'r1'];
  const { newest, asked, unsubscribe } = await list(queryClient, key);
  const around = held('around');
  const opening = openPagesAt(queryClient, key, { around: 'm5' }, () => around.page);
  await Promise.resolve();
  void queryClient.invalidateQueries({ queryKey: key });
  await vi.waitFor(() => {
    expect(newest).toHaveLength(2);
  });
  around.release();
  expect(await opening).toBe(true);
  newest[1]?.release();
  await vi.waitFor(() => {
    expect(asked).toEqual([null, null, '{"around":"m5"}']);
  });
  await vi.waitFor(() => {
    expect(queryClient.isFetching({ queryKey: key })).toBe(0);
  });
  expect(queryClient.getQueryData<MessagePages>(key)?.pages[0]?.items[0]?.id).toBe(
    '{"around":"m5"}',
  );
  unsubscribe();
});

test('without a refetch meanwhile the pages around a message are set and not asked again', async () => {
  const queryClient = new QueryClient();
  const key = ['chat', 'replies', 'r2'];
  const { asked, unsubscribe } = await list(queryClient, key);
  const page = { items: [{ id: 'around' }] } as MessagePage;
  expect(await openPagesAt(queryClient, key, { around: 'm5' }, () => Promise.resolve(page))).toBe(
    true,
  );
  expect(queryClient.getQueryData<MessagePages>(key)?.pages).toEqual([page]);
  expect(asked).toEqual([null]);
  unsubscribe();
});

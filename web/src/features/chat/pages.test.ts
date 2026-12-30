// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { InfiniteQueryObserver, QueryClient } from '@tanstack/react-query';

import {
  bothWays,
  type MessagePage,
  type MessagePages,
  newestWait,
  openPagesAt,
  type PageParam,
  refetchNewest,
  withNewest,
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

// The request for a new message can hang with the network that carried it,
// while the connection that told of the message is long back.
test('a new message whose page does not come is asked for once more, and not with every page', async () => {
  const wait = newestWait.ms;
  newestWait.ms = 5;
  const queryClient = new QueryClient();
  const key = ['chat', 'messages', 'c1'];
  const { asked, unsubscribe } = await list(queryClient, key);
  let requests = 0;
  await refetchNewest(queryClient, key, () =>
    ++requests === 1
      ? new Promise(() => undefined)
      : Promise.resolve({ items: [{ id: 'new' }, { id: 'newest' }] } as MessagePage),
  );
  expect(requests).toBe(2);
  expect(ids(queryClient, key)).toEqual(['new', 'newest']);
  expect(asked).toEqual([null]);
  unsubscribe();
  newestWait.ms = wait;
});

const ids = (queryClient: QueryClient, key: string[]) =>
  queryClient.getQueryData<MessagePages>(key)?.pages.flatMap((p) => p.items.map((m) => m.id));

test('a new message the list took in while the pages open around another is not lost', async () => {
  const queryClient = new QueryClient();
  const key = ['chat', 'replies', 'r1'];
  const { asked, unsubscribe } = await list(queryClient, key);
  const around = held('around');
  const opening = openPagesAt(queryClient, key, { around: 'm5' }, () => around.page);
  await refetchNewest(queryClient, key, () =>
    Promise.resolve({ items: [{ id: 'new' }, { id: 'newest' }] } as MessagePage),
  );
  around.release();
  expect(await opening).toBe(true);
  await vi.waitFor(() => {
    expect(asked).toEqual([null, '{"around":"m5"}']);
  });
  unsubscribe();
});

test('a new message told while the last page before it loads is read after that page', async () => {
  const queryClient = new QueryClient();
  const key = ['chat', 'messages', 'c1'];
  const last = held('last');
  const reads: string[] = [];
  const observer = new InfiniteQueryObserver(queryClient, {
    queryKey: key,
    ...bothWays,
    queryFn: ({ pageParam }: { pageParam: PageParam }) => {
      const at = JSON.stringify(pageParam ?? null);
      reads.push(at);
      return at.includes('after') && reads.length === 2
        ? last.page
        : Promise.resolve({
            items: [{ id: at }],
            ...(reads.length === 1 ? { prevCursor: 'p' } : {}),
          } as MessagePage);
    },
  });
  const unsubscribe = observer.subscribe(() => {});
  await vi.waitFor(() => {
    expect(observer.getCurrentResult().data?.pages).toHaveLength(1);
  });
  void observer.fetchPreviousPage();
  const told = refetchNewest(queryClient, key, () => Promise.reject(new Error('not asked')));
  expect(reads).toHaveLength(2);
  last.release();
  await told;
  expect(reads.length).toBeGreaterThan(2);
  unsubscribe();
});

test('an older answer that lands late does not take back a newer message', async () => {
  const queryClient = new QueryClient();
  const key = ['chat', 'replies', 'r1'];
  const { asked, unsubscribe } = await list(queryClient, key);
  const page = (...names: string[]) => ({ items: names.map((id) => ({ id })) }) as MessagePage;
  let answer: (page: MessagePage) => void = () => {};
  const slow = refetchNewest(
    queryClient,
    key,
    () =>
      new Promise((resolve) => {
        answer = resolve;
      }),
  );
  await refetchNewest(queryClient, key, () => Promise.resolve(page('two', 'one', 'newest')));
  answer(page('one', 'newest'));
  await slow;
  expect(ids(queryClient, key)).toEqual(['two', 'one', 'newest']);
  expect(asked).toEqual([null]);
  unsubscribe();
});

test('a fresh newest page takes the place of what the pages behind a short first one hold', () => {
  const page = (...names: string[]) =>
    ({ items: names.map((id) => ({ id })), nextCursor: names.at(-1) }) as MessagePage;
  const pages = [page('6'), page('5', '4'), page('3', '2', '1')];
  const at = [{ after: '5' }, { around: '4' }, { cursor: '4' }];
  expect(withNewest({ pages, pageParams: at }, page('7', '6', '5', '4', '3'))).toEqual({
    pages: [page('7', '6', '5', '4', '3'), { ...page('2', '1') }],
    pageParams: [undefined, { cursor: '4' }],
  });
});

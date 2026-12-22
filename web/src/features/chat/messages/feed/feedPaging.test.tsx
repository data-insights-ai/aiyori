// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { InfiniteData } from '@tanstack/react-query';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../../api/client';
import { setMockPageSize } from '../../mocks/chat';
import { mockMessageFromBob } from '../../mocks/fromBob';
import { addMessage, me, state } from '../../mocks/chatState';
import { http } from '../../../../mocks/http';
import { server } from '../../../../mocks/server';
import { signal } from '../../../../test/requests';
import { withNewest } from '../../pages';
import type { Message } from '../../queries';
import { engineering, general, jumpToFirstUnread, releaseThread, renderChat } from '../../testing';

// How the feed pages: a new message costs one request, and a link to a
// message pages at most so far before it gives up.

type Page = { items: Message[]; nextCursor?: string };
const message = (id: string) => ({ id }) as Message;
const pages = (...p: Page[]): InfiniteData<Page, { cursor: string } | undefined> => ({
  pages: p,
  pageParams: p.map((_, i) => (i === 0 ? undefined : { cursor: String(i) })),
});

/** The messages requests the mock server sees, by their query (null for
 * the newest page). */
function watchPages() {
  const seen: (string | null)[] = [];
  server.events.on('request:start', ({ request }) => {
    const url = new URL(request.url);
    if (/\/channels\/[^/]+\/messages$/.test(url.pathname) && request.method === 'GET')
      seen.push(url.search === '' ? null : url.search);
  });
  return seen;
}

/** #general with count more messages from Bob, oldest first, and their ids. */
function longGeneral(count: number) {
  const bob = state.messages.find((x) => x.channelId === general && x.authorId !== me());
  return Array.from({ length: count }, (_, i) =>
    addMessage(general, bob?.authorId ?? '', `Update ${String(i)}`),
  ).map((m) => m.id);
}

/** Moves to the first loaded message by key, which loads the older page:
 * there is no button, as scrolling up does it too. */
async function loadOlder(feed: HTMLElement) {
  await within(feed).findAllByRole('article');
  const current = feed.querySelector<HTMLElement>('article[tabindex="0"]');
  current?.focus();
  await userEvent.keyboard('{Home}');
}

// Pages of 10, so each test renders a few dozen messages: rendering
// hundreds made them slow on a busy machine.
beforeEach(() => {
  setMockPageSize(10);
});
afterEach(() => {
  server.events.removeAllListeners();
});

test('a fresh newest page goes in front of the loaded ones', () => {
  const old = pages(
    { items: [message('3'), message('2')], nextCursor: '2' },
    { items: [message('1')] },
  );
  const merged = withNewest(old, { items: [message('4'), message('3')], nextCursor: '3' });
  // What it pushed out goes into the page behind it, or while that is full
  // into one of its own, so a refetch of as many pages has them all.
  expect(merged?.pages.map((p) => p.items.map((m) => m.id))).toEqual([
    ['4', '3'],
    ['2', '1'],
  ]);
  expect(merged?.pageParams).toEqual([undefined, { cursor: '3' }]);
  const more =
    merged && withNewest(merged, { items: [message('5'), message('4')], nextCursor: '4' });
  expect(more?.pages.map((p) => p.items.map((m) => m.id))).toEqual([['5', '4'], ['3'], ['2', '1']]);
  expect(more?.pages.map((p) => p.nextCursor)).toEqual(['4', '3', undefined]);
  expect(more?.pageParams).toEqual([undefined, { cursor: '4' }, { cursor: '3' }]);
  // A gap between the fresh page and the loaded ones: every page loads again.
  expect(withNewest(old, { items: [message('9'), message('8')] })).toBeUndefined();
});

test('a new message refetches only the newest page, however many are loaded', async () => {
  const ada = state.messages[0]?.authorId ?? '';
  for (let i = 0; i < 24; i++) addMessage(general, ada, `Message ${String(i)}`);
  renderChat(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const loading = watchPages();
  await loadOlder(feed);
  await waitFor(() => {
    expect(loading).toHaveLength(1);
  });
  await waitFor(async () => {
    await loadOlder(feed);
    // Three pages loaded, the last one: the feed says it begins here.
    expect(within(feed).getByText('This is the beginning of #general.')).toBeInTheDocument();
  });
  server.events.removeAllListeners();

  const seen = watchPages();
  mockMessageFromBob(general, 'One more');
  expect(await within(feed).findByText('One more')).toBeInTheDocument();
  await waitFor(() => {
    expect(seen).toEqual([null]);
  });
});

test('what a page left open has loaded stays after a reaction reads the list anew', async () => {
  setMockPageSize(10);
  renderChat(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  await within(feed).findAllByRole('article');
  const loaded = () => within(feed).getAllByRole('article').at(-1)?.getAttribute('aria-posinset');
  for (let i = 0; i < 25; i++) {
    mockMessageFromBob(general, `News ${String(i)}`);
    await within(feed).findByText(`News ${String(i)}`);
  }
  const before = Number(loaded());
  const newest = state.messages.filter((m) => m.channelId === general).at(-1);
  await api.PUT('/messages/{messageId}/reactions/{emoji}', {
    params: { path: { messageId: newest?.id ?? '', emoji: '👍' } },
  });
  expect(
    await within(feed).findByRole('button', { name: '1 person reacted with thumbs up' }),
  ).toBeInTheDocument();
  expect(Number(loaded())).toBeGreaterThanOrEqual(before);
});

test('a new message while an older page loads stays', async () => {
  const ada = state.messages[0]?.authorId ?? '';
  for (let i = 0; i < 24; i++) addMessage(general, ada, `Message ${String(i)}`);
  const held = signal();
  server.use(
    // Holds an older page back, then lets the mock answer it.
    http.get('/channels/{channelId}/messages', async ({ request }) => {
      if (new URL(request.url).searchParams.has('cursor')) await held.when;
      return undefined;
    }),
  );
  renderChat(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  await loadOlder(feed);
  await waitFor(() => {
    expect(feed).toHaveAttribute('aria-busy', 'true');
  });
  expect(
    screen.getAllByRole('status').some((s) => s.textContent === 'Loading older messages…'),
  ).toBe(true);
  mockMessageFromBob(general, 'One more');
  expect(await within(feed).findByText('One more')).toBeInTheDocument();
  // The older page lands after the new message: it must not take it away.
  held.done();
  await waitFor(() => {
    expect(feed).toHaveAttribute('aria-busy', 'false');
  });
  expect(within(feed).getByText('One more')).toBeInTheDocument();
});

test('a reply that lands while the newest page is on its way keeps its count', async () => {
  let hold = false;
  const asked = signal();
  const held = signal();
  server.use(
    // The newest page as it was before the reply, answered after it.
    http.get('/channels/{channelId}/messages', async ({ request }) => {
      if (!hold || new URL(request.url).searchParams.has('cursor')) return undefined;
      hold = false;
      const before: unknown = await (await fetch(request.url)).json();
      asked.done();
      await held.when;
      return Response.json(before);
    }),
  );
  renderChat(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  await within(feed).findAllByRole('article');
  const seen = watchPages();
  hold = true;
  mockMessageFromBob(general, 'Where is the release?');
  await asked.when;
  const root = state.messages.at(-1)?.id ?? '';
  mockMessageFromBob(general, 'Tagged.', { threadRootId: root });
  expect(await within(feed).findByRole('button', { name: '1 reply' })).toBeInTheDocument();
  const before = seen.length;
  held.done();
  // The older page does not go over the pages written since: they load again.
  await waitFor(() => {
    expect(seen.length).toBeGreaterThan(before);
  });
  await waitFor(() => {
    expect(feed).toHaveAttribute('aria-busy', 'false');
  });
  expect(within(feed).getByRole('button', { name: '1 reply' })).toBeInTheDocument();
});

test('a link to a message elsewhere, or only in a thread, says so and starts at the newest', async () => {
  const elsewhere = state.messages.find((m) => m.channelId === engineering);
  const reply = state.messages.find((m) => m.threadRootId === releaseThread && !m.alsoInChannel);
  for (const target of [elsewhere?.id, reply?.id]) {
    const seen = watchPages();
    const channel = target === reply?.id ? engineering : general;
    renderChat(`/channels/${channel}?message=${target ?? ''}`);
    expect(
      await screen.findByText('This message is no longer here, or too far back to open.'),
    ).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByRole('heading', { level: 1 })).toHaveFocus();
    });
    expect(seen).toEqual([null]);
    server.events.removeAllListeners();
    cleanup();
  }
});

test('a link far back opens the page around it in one request, and pages both ways', async () => {
  const ids = longGeneral(40);
  const seen = watchPages();
  renderChat(`/channels/${general}?message=${ids[10] ?? ''}`);
  await waitFor(() => {
    expect(document.activeElement).toHaveTextContent('Update 10');
  });
  expect(seen).toEqual([null, `?around=${ids[10] ?? ''}`]);
  const feed = screen.getByRole('feed', { name: 'Messages' });
  expect(within(feed).queryByText('Update 39')).toBeNull();
  // End on the focused message reaches the last loaded, which loads the next page.
  await userEvent.keyboard('{End}');
  expect(await within(feed).findByText('Update 20')).toBeInTheDocument();
  expect(seen[2]).toMatch(/^\?after=/);
  // Back to the newest page in one request, focused there.
  await userEvent.click(screen.getByRole('button', { name: 'Jump to newest' }));
  await waitFor(() => {
    expect(document.activeElement).toHaveTextContent('Update 39');
  });
  expect(seen.slice(3)).toEqual([null]);
});

/** Jumps to the first unread message of #general, read up to readUpTo
 * (nothing for undefined), and returns the requests for its pages. */
async function jumpFromReadPosition(readUpTo: string | undefined, firstUnread: string) {
  if (readUpTo === undefined) state.reads.delete(general);
  else state.reads.set(general, readUpTo);
  const seen = watchPages();
  renderChat(`/channels/${general}`);
  await screen.findByRole('feed', { name: 'Messages' });
  await jumpToFirstUnread();
  await waitFor(() => {
    expect(document.activeElement).toHaveTextContent(firstUnread);
  });
  return seen;
}

test('the jump to the first unread far back opens the pages at the read position', async () => {
  const ids = longGeneral(40);
  const seen = await jumpFromReadPosition(ids[5], 'Update 6');
  expect(seen).toEqual([null, `?around=${ids[5] ?? ''}`]);
});

test('for someone who has read nothing it opens the pages at the oldest', async () => {
  longGeneral(40);
  const seen = await jumpFromReadPosition(undefined, 'Welcome');
  expect(seen).toEqual([null, '?after=00000000-0000-0000-0000-000000000000']);
});

test('a permalink to an old reply in a long thread opens the replies around it', async () => {
  const bob = state.messages.find((m) => m.channelId === engineering && m.authorId !== me());
  const ids = Array.from(
    { length: 24 },
    (_, i) =>
      addMessage(engineering, bob?.authorId ?? '', `Reply ${String(i)}`, {
        threadRootId: releaseThread,
      }).id,
  );
  const asked: (string | null)[] = [];
  server.events.on('request:start', ({ request }) => {
    const url = new URL(request.url);
    if (url.pathname.endsWith(`/messages/${releaseThread}/replies`))
      asked.push(url.search === '' ? null : url.search);
  });
  renderChat(`/channels/${engineering}?thread=${releaseThread}&message=${ids[5] ?? ''}`);
  await waitFor(() => {
    expect(document.activeElement).toHaveTextContent('Reply 5');
  });
  expect(asked).toEqual([null, `?around=${ids[5] ?? ''}`]);
  const replies = screen.getByRole('feed', { name: 'Replies' });
  expect(within(replies).queryByText('Reply 23')).toBeNull();
  await userEvent.keyboard('{End}');
  await waitFor(() => {
    expect(asked[2]).toMatch(/^\?after=/);
  });
});

test('an older page that did not arrive is not asked for again until Try again', async () => {
  const ada = state.messages[0]?.authorId ?? '';
  for (let i = 0; i < 24; i++) addMessage(general, ada, `Message ${String(i)}`);
  let failing = true;
  server.use(
    http.get('/channels/{channelId}/messages', ({ request }) => {
      if (failing && new URL(request.url).searchParams.has('cursor'))
        return Response.json({ message: 'unavailable' }, { status: 503 });
      return undefined;
    }),
  );
  renderChat(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const asked = watchPages();
  await loadOlder(feed);
  const alert = (await screen.findByText(/^Older messages did not load\./)).closest('p');
  if (!alert) throw new Error('no alert');
  expect(alert).toHaveAttribute('role', 'alert');
  const before = asked.length;
  await loadOlder(feed);
  expect(asked).toHaveLength(before);
  failing = false;
  await userEvent.click(within(alert).getByRole('button', { name: 'Try again' }));
  await waitFor(() => {
    expect(screen.queryByText(/^Older messages did not load\./)).toBeNull();
  });
  expect(asked.length).toBeGreaterThan(before);
});

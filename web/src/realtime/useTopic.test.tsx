// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { chatKeys } from '../features/chat';
import { mockRealtime } from '../mocks/realtime';
import { ConversationTopics, SignedInTopics, maxShownConversations, useTopic } from './useTopic';

function Follows({ topic }: { topic: string }) {
  useTopic(topic);
  return null;
}

function setup() {
  const client = new QueryClient();
  // What a page read of two conversations.
  for (const id of ['c1', 'c2']) client.setQueryData(chatKeys.messages(id), { pages: [] });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const stale = (id: string) => client.getQueryState(chatKeys.messages(id))?.isInvalidated;
  return { wrapper, stale };
}

test('who is signed in follows their own topic and no conversation’s', async () => {
  const { wrapper } = setup();
  render(<SignedInTopics me="u1" />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics().sort()).toEqual(
      ['directory', 'public-channels', 'user:u1'].sort(),
    );
  });
});

test('a conversation nobody shows any more is stale, and it alone', async () => {
  const { wrapper, stale } = setup();
  const page = render(<Follows topic="channel:c1" />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain('channel:c1');
  });
  expect(stale('c1')).toBe(false);
  page.unmount();
  await waitFor(() => {
    expect(stale('c1')).toBe(true);
  });
  expect(stale('c2')).toBe(false);
});

test('a conversation another part of the page still shows stays as it is', async () => {
  const { wrapper, stale } = setup();
  const thread = render(<Follows topic="channel:c1" />, { wrapper });
  const page = render(<Follows topic="channel:c1" />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain('channel:c1');
  });
  thread.unmount();
  // Past the tick the check waits.
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(stale('c1')).toBe(false);
  page.unmount();
  await waitFor(() => {
    expect(stale('c1')).toBe(true);
  });
});

test('a topic that is no conversation’s makes nothing stale when left', async () => {
  const { wrapper, stale } = setup();
  const page = render(<Follows topic="user:u1" />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain('user:u1');
  });
  page.unmount();
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(stale('c1')).toBe(false);
});

test('a page follows each conversation it shows messages of, once', async () => {
  const { wrapper, stale } = setup();
  const page = render(<ConversationTopics ids={['c2', 'c1', 'c2']} />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics().sort()).toEqual(['channel:c1', 'channel:c2']);
  });
  page.unmount();
  await waitFor(() => {
    expect(stale('c1')).toBe(true);
    expect(stale('c2')).toBe(true);
  });
});

test('a page follows no more conversations than a connection may subscribe to', async () => {
  const { wrapper } = setup();
  const ids = Array.from({ length: maxShownConversations + 25 }, (_, i) => `row${String(i)}`);
  render(<ConversationTopics ids={ids} />, { wrapper });
  // The first rows' conversations, which a person sees first.
  await waitFor(() => {
    expect(mockRealtime.topics()).toHaveLength(maxShownConversations);
  });
  expect(mockRealtime.topics()).toContain('channel:row0');
  expect(mockRealtime.topics()).not.toContain(`channel:row${String(maxShownConversations)}`);
});

test('all lists and blocks of a page share the places a connection has', async () => {
  const { wrapper, stale } = setup();
  const ids = Array.from({ length: maxShownConversations }, (_, i) => `row${String(i)}`);
  const list = render(<ConversationTopics ids={ids} />, { wrapper });
  const block = render(<ConversationTopics ids={['row0', 'c1']} />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics()).toHaveLength(maxShownConversations);
  });
  expect(mockRealtime.topics()).not.toContain('channel:c1');
  // Not heard, so what it showed is stale once it is gone.
  block.unmount();
  await waitFor(() => {
    expect(stale('c1')).toBe(true);
  });
  list.unmount();
  render(<ConversationTopics ids={['c1']} />, { wrapper });
  await waitFor(() => {
    expect(mockRealtime.topics()).toEqual(['channel:c1']);
  });
});

test('only the conversation on screen is read again when its subscription stands', async () => {
  const client = new QueryClient();
  for (const id of ['c1', 'c2']) client.setQueryData(chatKeys.channel(id), { id });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const stale = (id: string) => client.getQueryState(chatKeys.channel(id))?.isInvalidated;
  // A list's row follows c1 without showing it; a page shows c2.
  render(
    <>
      <ConversationTopics ids={['c1']} />
      <Follows topic="channel:c2" />
    </>,
    { wrapper },
  );
  await waitFor(() => {
    expect(mockRealtime.topics().sort()).toEqual(['channel:c1', 'channel:c2']);
  });
  for (const channelId of ['c1', 'c2'])
    mockRealtime.emit(`channel:${channelId}`, { type: 'channel.opened', channelId });
  await waitFor(() => {
    expect(stale('c2')).toBe(true);
  });
  expect(stale('c1')).toBe(false);
});

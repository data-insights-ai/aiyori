// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../app/queryClient';
import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { meQuery, type useMe } from '../identity';
import { slot } from '../slots';
import { useQuoteMessage } from './actions';
import { markedHere, plainTiming } from './encryptedHere';
import { type Channel, chatKeys, useChannel, useMyChannels, usePostMessage } from './queries';

// A server that calls an encrypted channel plain later gets no plain text
// of it from this browser (docs/explanation/encryption.md, "In the browser").

const channelId = crypto.randomUUID();
let encrypted = true;
const me = { id: crypto.randomUUID() } as NonNullable<ReturnType<typeof useMe>['data']>;
const posted: unknown[] = [];

/** The channel as the server shows it. */
const vault = (): Channel => ({
  id: channelId,
  name: 'vault',
  kind: 'private',
  encrypted,
  archived: false,
  assistantMode: 'mention',
  postingMode: 'everyone',
  readerReactions: true,
  readerReplies: true,
  linkPreviews: true,
  isDefault: false,
  topic: '',
  description: '',
  createdAt: '2026-12-01T00:00:00Z',
  createdBy: crypto.randomUUID(),
  role: 'owner',
});

beforeEach(() => {
  server.use(
    http.get('/channels/{channelId}', ({ response }) => response(200).json(vault())),
    http.get('/channels', ({ response }) => response(200).json({ items: [vault()] })),
    // What reaches the server as plain text is kept, and refused.
    ...(['/messages/{messageId}/quotes', '/channels/{channelId}/messages'] as const).map((path) =>
      http.post(path, async ({ request, response }) => {
        posted.push(await request.clone().json());
        return response('default').json(
          { title: 'refused', status: 422, type: 'about:blank' },
          { status: 422 },
        );
      }),
    ),
  );
});

/** A query client of the person signed in, and its provider. */
function signedIn() {
  const client = createQueryClient();
  client.setQueryData(meQuery.queryKey, me);
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  return { client, wrapper };
}

test('a channel once encrypted stays encrypted, and its composer sends no plain text', async () => {
  const { client, wrapper } = signedIn();
  const first = renderHook(() => useChannel(channelId), { wrapper });
  await waitFor(() => {
    expect(first.result.current.data?.encrypted).toBe(true);
  });
  first.unmount();

  encrypted = false;
  await client.invalidateQueries({ queryKey: chatKeys.channel(channelId) });
  const again = renderHook(() => useChannel(channelId), { wrapper });
  await waitFor(() => {
    expect(again.result.current.isFetching).toBe(false);
  });
  expect(again.result.current.data?.encrypted).toBe(true);

  const post = renderHook(() => usePostMessage(channelId), { wrapper });
  await post.result.current.mutateAsync({ markdown: 'a secret' }).catch(() => undefined);
  expect(posted).toEqual([]);
});

test('while a channel is not known, nothing is posted as plain text', async () => {
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  const post = renderHook(() => usePostMessage(crypto.randomUUID()), { wrapper });
  await expect(post.result.current.mutateAsync({ markdown: 'a secret' })).rejects.toThrow();
  expect(posted).toEqual([]);
});

/** A channel the server calls plain, read and cached as such. */
async function cachedPlain() {
  const signed = signedIn();
  encrypted = false;
  const channel = renderHook(() => useChannel(channelId), { wrapper: signed.wrapper });
  await waitFor(() => {
    expect(channel.result.current.data?.encrypted).toBe(false);
  });
  return { ...signed, channel };
}

test('a channel cached as plain but marked encrypted on this browser since takes no plain text', async () => {
  const { wrapper, channel } = await cachedPlain();
  // Marked as another tab or the crypto worker would, the cache untouched.
  await slot('sealing')[0]?.markSealed(me.id, channelId);
  expect(channel.result.current.data?.encrypted).toBe(false);

  const post = renderHook(() => usePostMessage(channelId), { wrapper });
  await expect(post.result.current.mutateAsync({ markdown: 'a secret' })).rejects.toThrow();
  expect(posted).toEqual([]);
});

test('a channel another tab marks encrypted is encrypted in this page’s cache at once', async () => {
  const { client, channel } = await cachedPlain();
  await markedHere(client);
  // Another tab of the person, on the marks' topic (sealedTopic); told
  // until this page listens.
  const tab = new BroadcastChannel(`aiyori-sealed-${me.id}`);
  await waitFor(() => {
    tab.postMessage(channelId);
    expect(channel.result.current.data?.encrypted).toBe(true);
  });
  tab.close();
});

test('a channel marked here but called plain by the server is no forward target', async () => {
  const { wrapper } = signedIn();
  encrypted = false;
  await slot('sealing')[0]?.markSealed(me.id, channelId);

  // The picker offers only what the person's list holds as plain.
  const mine = renderHook(() => useMyChannels(), { wrapper });
  await waitFor(() => {
    expect(mine.result.current.data?.find((c) => c.id === channelId)?.encrypted).toBe(true);
  });
  const quote = renderHook(() => useQuoteMessage(), { wrapper });
  await expect(
    quote.result.current.mutateAsync({
      messageId: crypto.randomUUID(),
      body: { channelId, markdown: 'a secret' },
    }),
  ).rejects.toThrow();
  expect(posted).toEqual([]);
});

test('marks that cannot answer refuse the write quickly instead of holding it', async () => {
  const { wrapper } = await cachedPlain();
  const sealing = slot('sealing')[0];
  if (!sealing) throw new Error('no sealing installed');
  vi.spyOn(sealing, 'knownSealed').mockReturnValue(new Promise(() => undefined));
  const within = plainTiming.answerWithin;
  plainTiming.answerWithin = 10;
  try {
    const post = renderHook(() => usePostMessage(channelId), { wrapper });
    await expect(post.result.current.mutateAsync({ markdown: 'a secret' })).rejects.toThrow();
    expect(posted).toEqual([]);
  } finally {
    plainTiming.answerWithin = within;
    vi.restoreAllMocks();
  }
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryObserver } from '@tanstack/react-query';
import { expect, test } from 'vitest';

import { mockRealtime } from '../../mocks/realtime';
import { createQueryClient } from '../../app/queryClient';
import { chatKeys } from '../chat/queries';
import { forgetAccount, identityKeys } from './queries';

const privateChannel = '0193a5d0-0000-7000-8000-00000000c0de';

function signedInAsAda() {
  const queryClient = createQueryClient();
  queryClient.setQueryData(identityKeys.me, { id: 'ada', displayName: 'Ada' });
  queryClient.setQueryData(chatKeys.channel(privateChannel), {
    id: privateChannel,
    name: 'leadership',
  });
  queryClient.setQueryData(chatKeys.messages(privateChannel), {
    pages: [{ items: [{ body: 'the board meets on Friday' }] }],
  });
  return queryClient;
}

// Ada opened a private channel and signed out; Bob signs in in the same
// tab. Nothing of Ada's may remain for Bob's visit to the channel's URL:
// queries never go stale on their own, so a cached one would show at once.
test('a new account finds nothing of the previous one in the page', async () => {
  const queryClient = signedInAsAda();
  const restarts = mockRealtime.restarts;
  await forgetAccount(queryClient);
  expect(queryClient.getQueryData(chatKeys.channel(privateChannel))).toBeUndefined();
  expect(queryClient.getQueryData(chatKeys.messages(privateChannel))).toBeUndefined();
  expect(
    queryClient
      .getQueryCache()
      .findAll()
      .map((q) => q.queryKey),
  ).toEqual([identityKeys.me]);
  expect(queryClient.getQueryData(identityKeys.me)).toBeUndefined();
  expect(mockRealtime.restarts).toBe(restarts + 1);
});

// A session that ended elsewhere keeps "nobody is signed in", which the
// page shows as sign-in, and forgets the rest.
test('an ended session forgets the account but knows nobody is signed in', async () => {
  const queryClient = signedInAsAda();
  queryClient.setQueryData(identityKeys.me, null);
  await forgetAccount(queryClient, true);
  expect(queryClient.getQueryData(chatKeys.messages(privateChannel))).toBeUndefined();
  expect(queryClient.getQueryData(identityKeys.me)).toBeNull();
});

// The preferences are watched above the router for the whole visit: the
// next account's theme must still reach their watcher, not a dropped query.
test('what the page still shows forgets the account and hears the next one', async () => {
  const queryClient = signedInAsAda();
  queryClient.setQueryData(identityKeys.preferences, { theme: 'dark' });
  const observer = new QueryObserver(queryClient, {
    queryKey: identityKeys.preferences,
    queryFn: () => ({ theme: 'auto' }),
  });
  const seen: unknown[] = [];
  const stop = observer.subscribe((result) => seen.push(result.data));
  await forgetAccount(queryClient, true);
  expect(queryClient.getQueryData(identityKeys.preferences)).toEqual({ theme: 'auto' });
  queryClient.setQueryData(identityKeys.preferences, { theme: 'light' });
  expect(seen.at(-1)).toEqual({ theme: 'light' });
  stop();
});

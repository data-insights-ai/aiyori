// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook } from '@testing-library/react';

import { createQueryClient } from '../../app/queryClient';
import { server } from '../../mocks/server';
import { engineering } from '../chat/testing';
import { meQuery } from '../identity';
import { resetIdentityMock } from '../identity/mocks/identity';
import { slot } from '../slots';
import { useSaveEntry } from './queries';

// An entry of a channel's record is the channel's text: a server that
// calls an encrypted channel plain later gets none of it (ADR 0006).
test('an entry of a channel marked encrypted here is not sent, though the server calls it plain', async () => {
  const sent: string[] = [];
  server.events.on('request:start', ({ request }) => {
    if (new URL(request.url).pathname.includes('/channel-entries/')) sent.push(request.method);
  });
  resetIdentityMock(true);
  const client = createQueryClient();
  const me = await client.query(meQuery);
  if (!me) throw new Error('not signed in');
  // #engineering of the chat mock, which the server calls plain.
  await slot('sealing')[0]?.markSealed(me.id, engineering);

  const save = renderHook(() => useSaveEntry(engineering), {
    wrapper: (props) => <QueryClientProvider client={client} {...props} />,
  });
  for (const confirm of [true, false])
    await expect(
      save.result.current.mutateAsync({
        id: crypto.randomUUID(),
        confirm,
        change: { text: 'a secret' },
      }),
    ).rejects.toThrow();
  expect(sent).toEqual([]);
  server.events.removeAllListeners('request:start');
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';

import { createQueryClient } from '../../../app/queryClient';
import { state as chat } from '../mocks/chatState';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { server } from '../../../mocks/server';
import { useChannelLookup } from './channelLookup';

function Names({ ids }: { ids: string[] }) {
  const lookup = useChannelLookup();
  return (
    <ul>
      {ids.map((id) => (
        <li key={id}>{lookup(id)?.name ?? '…'}</li>
      ))}
    </ul>
  );
}

test('the channels a screen names go out in one request, not one each', async () => {
  resetIdentityMock(true);
  const random = chat.channels.find((c) => c.name === 'random');
  if (!random) throw new Error('no #random');
  const unknown = Array.from({ length: 40 }, () => crypto.randomUUID());
  const asked: string[] = [];
  const record = ({ request }: { request: Request }) => {
    const path = new URL(request.url).pathname;
    if (path.includes('/channels/')) asked.push(path);
  };
  server.events.on('request:start', record);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <Names ids={[random.id, ...unknown]} />
    </QueryClientProvider>,
  );
  // Bob's #random, which the reader is not in, is named by the batch read.
  expect(await screen.findByText('random')).toBeInTheDocument();
  expect(asked.filter((p) => p.endsWith('/channels/by-id'))).toHaveLength(1);
  expect(asked.filter((p) => !p.endsWith('/channels/by-id'))).toEqual([]);
  server.events.removeListener('request:start', record);
});

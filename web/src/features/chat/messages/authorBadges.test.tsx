// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';

import { api } from '../../../api/client';
import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { researchAgent } from '../../invocations/mocks/agents';
import { KindBadge } from './AuthorBadges';

test("a person's own service account reads as their app", async () => {
  resetIdentityMock(true);
  const { data } = await api.POST('/service-accounts', {
    body: { displayName: 'Grok', personal: true },
  });
  const workspaces = await api.POST('/service-accounts', { body: { displayName: 'Nightly' } });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <KindBadge kind="service" authorId={data?.id ?? ''} />
      <KindBadge kind="service" authorId={workspaces.data?.id ?? ''} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('App of Ada Admin')).toBeInTheDocument();
  expect(screen.getByText('App')).toBeInTheDocument();
});

test('an outside agent reads as one, an assistant as one, and each says its calls are logged', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <KindBadge kind="service" authorId={researchAgent.id} />
      <KindBadge kind="assistant" authorId={researchAgent.id} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Outside agent')).toBeInTheDocument();
  expect(screen.getByText('Assistant')).toBeInTheDocument();
  expect(screen.getAllByText('Every call of an agent is logged.')).toHaveLength(2);
});

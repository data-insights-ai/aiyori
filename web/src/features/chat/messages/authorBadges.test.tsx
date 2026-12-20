// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen } from '@testing-library/react';

import { api } from '../../../api/client';
import { createQueryClient } from '../../../app/queryClient';
import { SignedInTopics } from '../../../realtime/useTopic';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { envelopes, mockRuntimeChanged, researchAgent } from '../../invocations/mocks/agents';
import { me } from '../mocks/chatState';
import { renderPage } from '../testing';
import { AutomationBadge, KindBadge } from './AuthorBadges';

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

test("another person's badge follows the owner's opt-out live", async () => {
  renderPage(
    () => <KindBadge kind="service" authorId={researchAgent.id} />,
    <SignedInTopics me={me()} />,
  );
  expect(await screen.findByText('Outside agent')).toBeInTheDocument();
  // The owner opts out elsewhere; the server tells the directory.
  act(() => {
    envelopes.delete(researchAgent.id);
    mockRuntimeChanged(researchAgent.id);
  });
  expect(await screen.findByText('App')).toBeInTheDocument();
  expect(screen.queryByText('Outside agent')).not.toBeInTheDocument();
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

test("a person's message their own workflow posted names the workflow", async () => {
  renderPage(() => (
    <>
      <AutomationBadge automation={{ workflowName: 'Morning digest' }} />
      <AutomationBadge automation={undefined} />
    </>
  ));
  expect(await screen.findByText('by workflow Morning digest')).toBeInTheDocument();
});

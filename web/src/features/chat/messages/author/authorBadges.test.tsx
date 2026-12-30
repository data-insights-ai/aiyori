// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, screen } from '@testing-library/react';

import { api } from '../../../../api/client';
import { createQueryClient } from '../../../../app/queryClient';
import { SignedInTopics } from '../../../../realtime/useTopic';
import { mockReleaseHelper } from '../../../assistant/mocks/assistants';
import { resetIdentityMock } from '../../../identity/mocks/identity';
import { seededAccount } from '../../../integrations/mocks/integrationAccounts';
import {
  mockAgentHost,
  mockRuntimeChanged,
  researchAgent,
  webhookHosts,
} from '../../../invocations/mocks/agents';
import { me } from '../../mocks/chatState';
import { renderPage } from '../../testing';
import { AutomationBadge, KindBadge } from './AuthorBadges';

test("a person's own agent outside reads as theirs, without a host until it can be asked", async () => {
  resetIdentityMock(true);
  const { data } = await api.POST('/agents', {
    body: { runtime: 'external', displayName: 'Grok', owner: 'me' },
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <KindBadge kind="agent" authorId={data?.id ?? ''} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Agent of Ada Admin · outside')).toBeInTheDocument();
});

test("an outside agent's badge names its webhook's host and follows its removal live", async () => {
  renderPage(
    () => <KindBadge kind="agent" authorId={researchAgent.id} />,
    <SignedInTopics me={me()} />,
  );
  expect(await screen.findByText(`Agent · outside · ${mockAgentHost}`)).toBeInTheDocument();
  // Its webhook is removed elsewhere; the server tells the directory.
  act(() => {
    webhookHosts.delete(researchAgent.id);
    mockRuntimeChanged(researchAgent.id);
  });
  expect(await screen.findByText('Agent · outside')).toBeInTheDocument();
});

test('a hosted agent reads as an agent and says its calls are logged; a workflow as a workflow', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <KindBadge kind="agent" authorId={mockReleaseHelper()?.id ?? ''} />
      <KindBadge kind="workflow" authorId={seededAccount('Deploy bot').id} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('Agent')).toBeInTheDocument();
  expect(screen.getByText('Workflow')).toBeInTheDocument();
  expect(screen.getAllByText('Every call of an agent is logged.')).toHaveLength(1);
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

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';

import { renderPage } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { researchAgent } from '../mocks/agents';
import { mockAgentHost, mockInvocation } from '../mocks/invocations';
import { turnOverAndBack } from '../testing';
import { AgentsAdminPage } from './AgentsAdminPage';

test('an admin turns mention without membership on and off for the workspace', async () => {
  renderPage(AgentsAdminPage);
  const toggle = await screen.findByRole('switch', {
    name: /People may ask agents where they are no member/,
  });
  await waitFor(() => {
    expect(toggle).toBeEnabled();
  });
  expect(toggle).toHaveAttribute('aria-checked', 'false');
  await turnOverAndBack(toggle, false);
});

test('the admins read the caps of every agent’s invocations', async () => {
  renderPage(AgentsAdminPage);
  const caps = await screen.findByRole('region', { name: 'Caps' });
  expect(await within(caps).findByText('30 an hour')).toBeInTheDocument();
  expect(within(caps).getByText('Per person')).toBeInTheDocument();
  expect(within(caps).getByText('60 an hour')).toBeInTheDocument();
  expect(within(caps).getByText('Per conversation')).toBeInTheDocument();
});

test("the admins' log names each call by its agent, asker, trigger and grant", async () => {
  const [ada] = mockAccounts();
  mockInvocation({
    id: '0193a5d0-0000-7000-a300-000000000001',
    agentId: researchAgent.id,
    ...(ada ? { askerId: ada.id } : {}),
    trigger: 'mention',
    hops: 0,
    grant: 'message',
    documents: false,
    runtime: 'external',
    host: mockAgentHost,
    outcome: 'delivered',
    createdAt: '2026-12-01T10:00:00Z',
  });
  renderPage(AgentsAdminPage);
  const log = await screen.findByRole('list', { name: 'Invocations' });
  const entry = await within(log).findByText(/Research agent · asked by Ada Admin · Mention/);
  expect(entry).toHaveTextContent(
    'reads: The message that asks it · 0 hops · sent to agent.example',
  );
  expect(within(log).getByText('Delivered')).toBeInTheDocument();
});

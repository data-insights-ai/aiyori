// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { createQueryClient } from '../../../app/queryClient';
import { mockMeAs, resetIdentityMock } from '../../identity/mocks/identity';
import { resetWorkspaceMock } from '../../workspace/mocks/workspace';
import { resetIntegrations } from '../mocks/integrationState';
import { AccountWebhookSection } from './AccountWebhookSection';

type User = components['schemas']['User'];

beforeEach(() => {
  resetIdentityMock(true);
  resetWorkspaceMock();
  resetIntegrations();
});

async function grok(): Promise<User> {
  const { data } = await api.POST('/service-accounts', { body: { displayName: 'Grok' } });
  if (!data) throw new Error('no account');
  return data;
}

function renderSection(account: User, set: boolean) {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AccountWebhookSection account={account} set={set} />
    </QueryClientProvider>,
  );
}

test('the owner sets their account’s webhook and sees its secret once', async () => {
  mockMeAs('member');
  const account = await grok();
  renderSection(account, true);
  await userEvent.click(await screen.findByRole('button', { name: 'Set a webhook for Grok' }));
  await userEvent.type(screen.getByLabelText('Webhook URL'), 'https://tool.example.org/aiyori');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findByText('https://tool.example.org/aiyori')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Replace secret of Grok' })).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Delete the webhook of Grok' })).toBeInTheDocument();
});

test('who may not set it reads it without a way to change it', async () => {
  mockMeAs('member');
  const account = await grok();
  const { response } = await api.PUT('/service-accounts/{userId}/webhook', {
    params: { path: { userId: account.id } },
    body: { url: 'https://tool.example.org/aiyori' },
  });
  expect(response.status).toBe(201);
  renderSection(account, false);
  expect(await screen.findByText('https://tool.example.org/aiyori')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull();
  expect(screen.getByRole('heading', { level: 3, name: 'Webhook' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Replace secret of Grok' })).toBeNull();
});

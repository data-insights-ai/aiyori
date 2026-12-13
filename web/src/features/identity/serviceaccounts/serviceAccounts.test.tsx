// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { createQueryClient } from '../../../app/queryClient';
import { openRecord } from '../../../test/dialogs';
import { resetWorkspaceMock } from '../../workspace/mocks/workspace';
import { ServiceAccountsAdminPage } from '../accounts/AdminPage';
import { mockMeAs, resetIdentityMock } from '../mocks/identity';
import { MyServiceAccounts } from './MyServiceAccounts';
import { createServiceAccount } from './testing';

function renderPage(page: () => React.ReactNode) {
  render(<QueryClientProvider client={createQueryClient()}>{page()}</QueryClientProvider>);
}

beforeEach(() => {
  resetIdentityMock(true);
  resetWorkspaceMock();
});

test('a member creates their own service account, a chat-only key for it, and disables it', async () => {
  mockMeAs('member');
  renderPage(() => <MyServiceAccounts />);
  expect(await screen.findByText('No service accounts yet')).toBeInTheDocument();
  const account = await createServiceAccount('Grok');
  await userEvent.click(account.getByRole('button', { name: 'New key for Grok' }));
  const form = within(await screen.findByRole('dialog', { name: 'New key' }));
  // Its keys start at the conversations, nothing else.
  expect(
    within(await form.findByRole('group', { name: 'Channels and messages' })).getByRole('radio', {
      name: 'Read and change',
    }),
  ).toBeChecked();
  expect(
    within(form.getByRole('group', { name: 'People and accounts' })).getByRole('radio', {
      name: 'No access',
    }),
  ).toBeChecked();
  await userEvent.type(form.getByLabelText('Name of the key'), 'grok');
  await userEvent.click(form.getByRole('button', { name: 'Create key' }));
  await userEvent.click(await form.findByRole('button', { name: 'Done' }));
  expect(await account.findByRole('heading', { name: 'grok' })).toBeInTheDocument();

  // Disabling ends its keys for good, so it asks first.
  await userEvent.click(account.getByRole('button', { name: 'Disable Grok' }));
  const ask = within(await screen.findByRole('dialog', { name: 'Disable Grok' }));
  await userEvent.click(ask.getByRole('button', { name: 'Disable' }));
  expect(await screen.findByText('Disabled')).toBeInTheDocument();
  expect(account.queryByRole('button', { name: 'New key for Grok' })).toBeNull();
});

test('when only admins may, a member is told so and offered nothing to create', async () => {
  mockMeAs('member');
  resetWorkspaceMock({ serviceAccountCreation: 'admins' });
  renderPage(() => <MyServiceAccounts />);
  expect(await screen.findByText(/only admins create service accounts/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'New service account' })).toBeNull();
  // The server refuses all the same.
  const { response } = await api.POST('/service-accounts', { body: { displayName: 'Grok' } });
  expect(response.status).toBe(403);
});

test('the admins see whose a service account is and take no key for it', async () => {
  const { error } = await api.POST('/service-accounts', {
    body: { displayName: 'Claude', personal: true },
  });
  expect(error).toBeUndefined();
  renderPage(() => <ServiceAccountsAdminPage />);
  expect(await screen.findByText('Owned by Ada Admin')).toBeInTheDocument();
  const admin = await openRecord('Claude');
  expect(admin.queryByRole('button', { name: 'New key for Claude' })).toBeNull();
  expect(admin.getByText(/Only its owner creates keys for it/)).toBeInTheDocument();
});

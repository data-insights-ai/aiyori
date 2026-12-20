// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { openNew, openRecord } from '../../../test/dialogs';
import { chatPages, renderChat, renderPage } from '../../chat/testing';
import { AgentsAdminPage } from '../../invocations/admin';
import { AgentsSettingsPage } from '../../invocations/settings';
import { resetWorkspaceMock } from '../../workspace/mocks/workspace';
import { mockMeAs } from '../mocks/identity';
import { createServiceAccount } from './testing';

// The agents that run outside on the Agents pages, which list every
// agent (listAgents) and open its runtime's dialog. renderPage signs
// in as Ada, an admin; mockMeAs makes her a member after that.

beforeEach(() => {
  resetWorkspaceMock();
});

test('a member creates their own agent that runs outside, a chat-only key for it, and disables it', async () => {
  renderPage(AgentsSettingsPage);
  mockMeAs('member');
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
  expect(await account.findByText('Disabled')).toBeInTheDocument();
  expect(account.queryByRole('button', { name: 'New key for Grok' })).toBeNull();
});

test('when only admins may, a member is offered no agent that runs outside and told why', async () => {
  resetWorkspaceMock({ serviceAccountCreation: 'admins' });
  renderPage(AgentsSettingsPage);
  mockMeAs('member');
  const chooser = await openNew('New agent');
  const outside = chooser.getByRole('radio', { name: /^Outside/ });
  await waitFor(() => {
    expect(outside).toBeDisabled();
  });
  expect(chooser.getByText(/only admins create agents that run outside/)).toBeInTheDocument();
  expect(chooser.getByRole('radio', { name: /^In Aiyori/ })).toBeEnabled();
  // The server refuses all the same.
  const { response } = await api.POST('/agents', {
    body: { runtime: 'external', displayName: 'Grok', owner: 'me' },
  });
  expect(response.status).toBe(403);
});

test('the admins see whose an outside agent is and take no key for it', async () => {
  const router = renderChat('/settings/agents', [
    ...chatPages,
    { path: '/settings/agents', component: AgentsSettingsPage },
    { path: '/admin/agents', component: AgentsAdminPage },
  ]);
  // Ada's own, made in her settings.
  await createServiceAccount('Claude');
  await userEvent.click(screen.getByRole('button', { name: 'Close' }));
  await router.navigate({ to: '/admin/agents' });
  await userEvent.click(await screen.findByRole('tab', { name: "People's" }));
  const admin = await openRecord('Claude');
  expect(admin.getByText('Owned by Ada Admin')).toBeInTheDocument();
  expect(admin.queryByRole('button', { name: 'New key for Claude' })).toBeNull();
  expect(admin.getByText(/Only its owner creates keys for it/)).toBeInTheDocument();
});

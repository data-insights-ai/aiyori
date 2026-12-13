// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../mocks/identity';
import { resetOAuthMock } from '../mocks/oauth';
import { McpClients } from '.';

beforeEach(() => {
  resetIdentityMock(true);
  resetOAuthMock();
});

function renderClients() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <McpClients />
    </QueryClientProvider>,
  );
}

test('an admin registers a confidential client and sees its secret once', async () => {
  renderClients();
  const section = await screen.findByRole('region', { name: 'MCP clients registered in advance' });
  expect(await within(section).findByText('Team Desk')).toBeInTheDocument();
  expect(within(section).getByText('Returns to desk.example.org')).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: 'Register an MCP client' }));
  const dialog = await screen.findByRole('dialog');
  await userEvent.type(within(dialog).getByLabelText(/^Name/), 'Studio');
  await userEvent.type(
    within(dialog).getByLabelText(/^Redirect URIs/),
    'http://127.0.0.1/callback{enter}com.example.studio:/callback',
  );
  await userEvent.click(within(dialog).getByRole('checkbox', { name: /^Confidential/ }));
  await userEvent.click(within(dialog).getByRole('button', { name: 'Register' }));
  expect(await within(dialog).findByText('Studio is registered')).toBeInTheDocument();
  expect(within(dialog).getByText('aiyori_ocs_mock')).toBeInTheDocument();
});

test('deleting a client asks first and then removes it', async () => {
  renderClients();
  const section = await screen.findByRole('region', { name: 'MCP clients registered in advance' });
  await userEvent.click(await within(section).findByRole('button', { name: 'Delete' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete Team Desk?' });
  expect(
    within(confirm).getByText(/Every connection of this client ends at once/),
  ).toBeInTheDocument();
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
  await waitFor(() => {
    expect(within(section).queryByText('Team Desk')).not.toBeInTheDocument();
  });
  expect(within(section).getByText('No client is registered.')).toBeInTheDocument();
});

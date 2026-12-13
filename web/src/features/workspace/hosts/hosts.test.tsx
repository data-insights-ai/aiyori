// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { openRecord } from '../../../test/dialogs';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { AllowedHosts } from './AllowedHosts';

// The internal hosts on the mocks (src/features/workspace/mocks/hosts.ts),
// signed in as Ada, an admin: deploy.internal.example.org:8443 is listed.

function renderPage(page: React.ReactNode) {
  render(<QueryClientProvider client={createQueryClient()}>{page}</QueryClientProvider>);
}

beforeEach(() => {
  resetIdentityMock(true);
});

test('internal hosts are entries of host and port', async () => {
  renderPage(<AllowedHosts />);
  expect(
    await screen.findByRole('heading', { name: 'deploy.internal.example.org:8443' }),
  ).toBeInTheDocument();
  const allow = async (entry: string) => {
    await userEvent.click(screen.getByRole('button', { name: 'Allow host' }));
    const form = within(await screen.findByRole('dialog', { name: 'Allow host' }));
    await userEvent.type(form.getByLabelText('Host and port'), entry);
    await userEvent.click(form.getByRole('button', { name: 'Allow host' }));
    return form;
  };
  const form = await allow('ci.internal.example.org');
  expect(await form.findByRole('alert')).toHaveTextContent('a host and a port');
  await userEvent.type(form.getByLabelText('Host and port'), ':8080');
  await userEvent.click(form.getByRole('button', { name: 'Allow host' }));
  expect(
    await screen.findByRole('heading', { name: 'ci.internal.example.org:8080' }),
  ).toBeInTheDocument();
  await allow('[[FD12::1]:80');
  expect(await screen.findByRole('heading', { name: '[fd12::1]:80' })).toBeInTheDocument();
  const host = await openRecord('deploy.internal.example.org:8443');
  // The record deletes in its danger panel and does not repeat the page's intro.
  expect(host.getByRole('region', { name: 'Danger zone' })).toBeInTheDocument();
  expect(host.queryByText(/never reach private/)).not.toBeInTheDocument();
  await userEvent.click(
    host.getByRole('button', { name: 'Remove deploy.internal.example.org:8443' }),
  );
  await waitFor(() => {
    expect(
      screen.queryByRole('heading', { name: 'deploy.internal.example.org:8443' }),
    ).not.toBeInTheDocument();
  });
});

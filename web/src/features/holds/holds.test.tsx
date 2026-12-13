// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../app/queryClient';
import { mockMeAs, resetIdentityMock } from '../identity/mocks/identity';
import { HoldsPage } from './HoldsPage';

function renderPage() {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <HoldsPage />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  resetIdentityMock(true);
  mockMeAs('compliance');
});

async function giveReason(dialogName: string, submit: string) {
  const dialog = await screen.findByRole('dialog', { name: dialogName });
  await userEvent.type(within(dialog).getByLabelText(/^Reason/), 'Counsel asked');
  await userEvent.click(within(dialog).getByRole('button', { name: submit }));
}

test('a compliance account puts a channel on hold, exports it and releases it, each with a reason', async () => {
  renderPage();
  await userEvent.click(await screen.findByRole('button', { name: 'New hold' }));
  const form = await screen.findByRole('dialog', { name: 'New hold' });
  await userEvent.type(within(form).getByLabelText(/^Matter/), 'Acme v. Example');
  const create = within(form).getByRole('button', { name: 'Put on hold' });
  expect(create).toBeDisabled();
  await userEvent.type(within(form).getByRole('combobox', { name: /^Channels/ }), 'deal');
  await userEvent.click(await within(form).findByRole('option', { name: /deal-room/ }));
  await userEvent.type(within(form).getByLabelText(/^Reason/), 'Claim expected');
  await userEvent.click(create);

  await userEvent.click(await screen.findByRole('button', { name: /Acme v. Example/ }));
  const hold = await screen.findByRole('dialog', { name: 'Acme v. Example' });
  expect(within(hold).getByText('deal-room')).toBeInTheDocument();
  await userEvent.click(within(hold).getByRole('button', { name: 'Export' }));
  await giveReason('Export the hold', 'Export');
  expect(await within(hold).findByText('Ready')).toBeInTheDocument();

  await userEvent.click(within(hold).getByRole('button', { name: 'Release' }));
  await giveReason('Release “Acme v. Example”', 'Release');
  expect(await within(hold).findByText(/^Released on/)).toBeInTheDocument();
});

test('the page shows the key that verifies exports and the ban on encrypted channels', async () => {
  renderPage();
  expect(await screen.findByText('3f2a9c1b7d4e5f60')).toBeInTheDocument();
  // The key stands on a panel of its own, named by its title.
  expect(
    within(screen.getByRole('region', { name: 'Export signing key' })).getByText(
      '3f2a9c1b7d4e5f60',
    ),
  ).toBeInTheDocument();
  await userEvent.click(
    screen.getByRole('switch', { name: /Forbid new encrypted channels while a hold is active/ }),
  );
  await giveReason('Forbid new encrypted channels while a hold is active', 'Save');
  expect(
    await screen.findByRole('switch', { name: /Forbid new encrypted channels/ }),
  ).toBeChecked();
});

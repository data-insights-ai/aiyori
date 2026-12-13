// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { OrganizationInstructions } from '.';

function renderSection(manage: boolean) {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <OrganizationInstructions manage={manage} />
    </QueryClientProvider>,
  );
  return screen.findByRole('region', { name: 'Instructions for every assistant' });
}

test('an admin sets the instructions for every assistant, and empty removes them', async () => {
  const section = await renderSection(true);
  expect(
    await within(section).findByText('No instructions for every assistant.'),
  ).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: 'Edit instructions' }));
  await userEvent.type(within(section).getByLabelText('Instructions'), 'Never name a customer.');
  await userEvent.click(within(section).getByRole('button', { name: 'Save instructions' }));
  expect(await within(section).findByText('Never name a customer.')).toBeInTheDocument();
  expect(within(section).queryByLabelText('Instructions')).not.toBeInTheDocument();

  await userEvent.click(within(section).getByRole('button', { name: 'Edit instructions' }));
  expect(within(section).getByLabelText('Instructions')).toHaveValue('Never name a customer.');
  await userEvent.clear(within(section).getByLabelText('Instructions'));
  await userEvent.click(within(section).getByRole('button', { name: 'Save instructions' }));
  await waitFor(() => {
    expect(within(section).getByText('No instructions for every assistant.')).toBeInTheDocument();
  });
});

test('a member reads them and cannot change them', async () => {
  const section = await renderSection(false);
  expect(await within(section).findByText(/never override them/)).toBeInTheDocument();
  expect(
    await within(section).findByText('No instructions for every assistant.'),
  ).toBeInTheDocument();
  expect(
    within(section).queryByRole('button', { name: 'Edit instructions' }),
  ).not.toBeInTheDocument();
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { MorningSummary } from './MorningSummary';

test('a person sets up the offered morning summary of their new assistant', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <MorningSummary assistantId="0193a5d0-0000-7000-8000-0000000000e2" name="Research Aid" />
    </QueryClientProvider>,
  );
  expect(
    screen.getByRole('region', { name: 'A morning summary from Research Aid' }),
  ).toBeInTheDocument();
  expect(screen.getByText(/Research Aid can write you a summary on weekdays/)).toBeInTheDocument();
  await userEvent.clear(screen.getByLabelText('At'));
  await userEvent.type(screen.getByLabelText('At'), '07:30');
  await userEvent.click(screen.getByRole('button', { name: 'Set up the morning summary' }));
  expect(
    await screen.findByText('The morning summary comes on weekdays at 07:30.'),
  ).toBeInTheDocument();
});

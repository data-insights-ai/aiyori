// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { KillSwitches } from './KillSwitches';

// The kill switches on the mocks (src/features/workspace/mocks/switches.ts),
// signed in as Ada, an admin: every module is on.

beforeEach(() => {
  resetIdentityMock(true);
});

test('an admin switches a module off and its parts, listed under it, follow', async () => {
  render(
    <QueryClientProvider client={createQueryClient()}>
      <KillSwitches />
    </QueryClientProvider>,
  );
  const assistants = await screen.findByRole('switch', { name: 'AI assistants' });
  expect(assistants).toBeChecked();
  const parts = within(screen.getByRole('list', { name: 'AI assistants' }));
  expect(parts.getAllByRole('switch')).toHaveLength(4);
  expect(screen.queryByRole('switch', { name: /Legal holds/ })).not.toBeInTheDocument();
  await userEvent.click(assistants);
  await waitFor(() => {
    expect(screen.getByRole('switch', { name: 'AI assistants' })).not.toBeChecked();
  });
  expect(parts.getByRole('switch', { name: 'Assistant runs' })).toHaveAccessibleDescription(
    'Off with its module',
  );
});

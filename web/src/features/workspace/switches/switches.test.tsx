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
  const assistants = await screen.findByRole('switch', { name: 'AI agents' });
  expect(assistants).toBeChecked();
  const parts = within(screen.getByRole('list', { name: 'AI agents' }));
  expect(parts.getAllByRole('switch')).toHaveLength(4);
  expect(screen.queryByRole('switch', { name: /Legal holds/ })).not.toBeInTheDocument();
  await userEvent.click(assistants);
  // One slip must not stop a module for everyone: it asks first.
  const ask = async () =>
    within(await screen.findByRole('dialog', { name: /Switch “AI agents” off/ }));
  await userEvent.click((await ask()).getByRole('button', { name: 'Cancel' }));
  expect(assistants).toBeChecked();
  await userEvent.click(assistants);
  await userEvent.click((await ask()).getByRole('button', { name: 'Switch off' }));
  await waitFor(() => {
    expect(screen.getByRole('switch', { name: 'AI agents' })).not.toBeChecked();
  });
  expect(parts.getByRole('switch', { name: 'Agent runs' })).toHaveAccessibleDescription(
    'Off with its module',
  );
  // On again asks nothing.
  await userEvent.click(screen.getByRole('switch', { name: 'AI agents' }));
  await waitFor(() => {
    expect(screen.getByRole('switch', { name: 'AI agents' })).toBeChecked();
  });
});

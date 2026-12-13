// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The Encryption tab names only the reader You: someone in the group whose
// key this device does not hold is shown with a warning, never hidden.
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';

import { createQueryClient } from '../../../app/queryClient';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { GroupPeople } from './GroupPeople';

// The signed-in person of the identity mock.
const me = '0193a5d0-0000-7000-8000-000000000001';
const known = crypto.randomUUID();
const stranger = crypto.randomUUID();

test('only the reader is You; a member without a known key is warned of', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <GroupPeople
        people={[me, known, stranger]}
        known={new Map([[known, { userId: known, fingerprint: '12345 67890', verified: false }]])}
      />
    </QueryClientProvider>,
  );
  const group = screen.getByRole('region', { name: 'People in the encrypted group' });
  expect(await within(group).findByText('You')).toBeVisible();
  expect(within(group).getAllByText('You')).toHaveLength(1);
  expect(within(group).getByText('12345 67890')).toBeVisible();
  expect(within(group).getByText('Key unknown: not checked on this device')).toBeVisible();
});

test('a person whose key changed shows the change, not an old comparison', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <GroupPeople
        people={[me, known]}
        known={new Map([[known, { userId: known, fingerprint: '12345 67890', verified: true }]])}
        changed={new Set([known])}
      />
    </QueryClientProvider>,
  );
  const group = screen.getByRole('region', { name: 'People in the encrypted group' });
  expect(await within(group).findByText('Key changed: compare above')).toBeVisible();
  expect(within(group).queryByText('Compared')).not.toBeInTheDocument();
});

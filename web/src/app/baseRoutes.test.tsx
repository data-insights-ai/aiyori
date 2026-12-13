// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';

import { mockAccounts } from '../features/identity/mocks/identity';
import { mockRealtime } from '../mocks/realtime';
import { matchOnly } from '../test/media';
import { renderApp } from './testing';

test("a phone's start screen, which shows its own list instead of the page, follows the person's topics", async () => {
  matchOnly('(max-width: 720px)');
  renderApp('/');
  const [ada] = mockAccounts();
  const home = await screen.findByRole('region', { name: 'Aiyori' });
  expect(await within(home).findByRole('link', { name: /^engineering/ })).toBeInTheDocument();
  await waitFor(() => {
    expect(mockRealtime.topics()).toEqual(
      expect.arrayContaining([`user:${ada?.id ?? ''}`, 'public-channels', 'directory']),
    );
  });
});

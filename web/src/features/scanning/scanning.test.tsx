// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { act, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { SignedInTopics } from '../../realtime/useTopic';
import { me } from '../chat/mocks/chatState';
import { chatPages, renderChat } from '../chat/testing';
import { mockAccounts } from '../identity/mocks/identity';
import { mockBackfillWaiting, resetScanningMock } from './mocks/scanning';
import { ScanningSettings } from './ScanningSettingsPanel';

// Malware scanning on the mocks (src/features/scanning/mocks/scanning.ts):
// off until an admin sets up a scanner; Ada, signed in, is an admin.

/** The realtime topics, which carry an admin's scanning.changed. */
function WithTopics() {
  return (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  );
}

function renderAdmin(live = false) {
  renderChat(
    '/admin/scanning',
    [...chatPages, { path: '/admin/scanning', component: ScanningSettings }],
    live ? WithTopics : undefined,
  );
}

test('an admin points the workspace at an ICAP scanner and chooses its rules', async () => {
  renderAdmin();
  const section = within(await screen.findByRole('region', { name: 'Scanning of uploads' }));
  expect(section.getByText('Nowhere')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('radio', { name: /^ICAP scanner/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save malware scanning' }));
  // The browser's own check: the address is required.
  expect(section.getByLabelText(/Scanner address/)).toBeInvalid();
  await userEvent.type(
    section.getByLabelText(/Scanner address/),
    'icap://clamav.internal:1344/srv_clamav',
  );
  const size = section.getByLabelText(/Largest file checked/);
  await userEvent.clear(size);
  await userEvent.type(size, '50');
  await userEvent.click(section.getByRole('radio', { name: 'Refuse the upload' }));
  await userEvent.click(section.getByRole('radio', { name: /^Release files unchecked/ }));
  const after = section.getByLabelText(/Release after/);
  await userEvent.clear(after);
  await userEvent.type(after, '120');
  await userEvent.click(screen.getByRole('button', { name: 'Save malware scanning' }));
  expect(await section.findByText('clamav.internal')).toBeInTheDocument();
  expect(section.getByText('50')).toBeInTheDocument();
  expect(section.getByText('Refuse the upload')).toBeInTheDocument();
  expect(section.getByText('120')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  await userEvent.click(section.getByRole('radio', { name: /^Off/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save malware scanning' }));
  expect(await section.findByText('Nowhere')).toBeInTheDocument();
});

test('people who are no admins read where files go and which are checked, not the address', async () => {
  resetScanningMock({ mode: 'icap', url: 'icaps://scanner.example.com/avscan' });
  const me = mockAccounts()[0];
  if (!me) throw new Error('nobody signed in');
  me.role = 'member';
  try {
    const answer: unknown = await (await fetch('/api/v1/scanning-settings')).json();
    expect(answer).toEqual({
      mode: 'icap',
      host: 'scanner.example.com',
      maxSize: 104857600,
      overLimit: 'store',
    });
  } finally {
    me.role = 'admin';
  }
});

test('an admin sees how many stored files are still to check, and sets the pace', async () => {
  resetScanningMock({
    mode: 'icap',
    url: 'icap://clamav.internal/srv_clamav',
    backfillWaiting: 12,
  });
  renderAdmin();
  const section = within(await screen.findByRole('region', { name: 'Scanning of uploads' }));
  expect(section.getByText('12 files')).toBeInTheDocument();
  await userEvent.click(section.getByRole('button', { name: 'Edit' }));
  const pace = section.getByLabelText(/Stored files checked per minute/);
  await userEvent.clear(pace);
  await userEvent.type(pace, '20');
  await userEvent.click(screen.getByRole('button', { name: 'Save malware scanning' }));
  expect(await section.findByText('20')).toBeInTheDocument();
});

test('the count of stored files still to check follows the server live', async () => {
  resetScanningMock({
    mode: 'icap',
    url: 'icap://clamav.internal/srv_clamav',
    backfillWaiting: 12,
  });
  renderAdmin(true);
  const section = within(await screen.findByRole('region', { name: 'Scanning of uploads' }));
  expect(section.getByText('12 files')).toBeInTheDocument();
  act(() => {
    mockBackfillWaiting(8, me());
  });
  expect(await section.findByText('8 files')).toBeInTheDocument();
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import type { ReactNode } from 'react';

import { api } from '../../api/client';
import { createQueryClient } from '../../app/queryClient';
import { ConfirmItsYouDialog } from '../identity/confirm/ConfirmItsYouDialog';
import { resetIdentityMock } from '../identity/mocks/identity';
import { ceremonies } from '../identity/webauthn';
import { RetentionPanel } from './retention/RetentionPanel';
import { ChannelRetentionTab } from './retention/ChannelRetentionTab';
import { DeleteUserButton } from './privacy/DeleteUserButton';
import { PrivacyPage } from './privacy/PrivacyPage';

function renderPage(page: ReactNode) {
  render(<QueryClientProvider client={createQueryClient()}>{page}</QueryClientProvider>);
}

beforeEach(() => {
  resetIdentityMock(true);
});

test('the privacy page says what is kept how long and offers the export', async () => {
  renderPage(<PrivacyPage />);
  const kept = await screen.findByRole('region', { name: 'How long things are kept' });
  expect(await within(kept).findByText('for ever')).toBeInTheDocument();
  expect(within(kept).getByText('90 days once read, at most 365 days')).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Download your data' })).toHaveAttribute(
    'href',
    '/api/v1/me/export',
  );
});

/** Asks to delete the account on the privacy page and says yes. */
async function deleteMyAccount() {
  await userEvent.click(await screen.findByRole('button', { name: 'Delete my account' }));
  const dialog = await screen.findByRole('dialog', { name: 'Delete your account for good?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete my account' }));
}

test('deleting one’s account from an old sign-in confirms it is you first', async () => {
  Object.assign(ceremonies, { getPasskey: vi.fn().mockResolvedValue({ id: 'credential' }) });
  renderPage(
    <>
      <PrivacyPage />
      <ConfirmItsYouDialog />
    </>,
  );
  // The mock's session is from a sign-in long ago.
  await deleteMyAccount();
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(await within(ask).findByRole('button', { name: 'Use passkey' }));
  await expect.poll(async () => (await api.GET('/me')).response.status).toBe(401);
});

test('after a fresh sign-in the account is deleted and nobody is signed in', async () => {
  await api.POST('/login', { body: {} as never });
  renderPage(<PrivacyPage />);
  await deleteMyAccount();
  await expect.poll(async () => (await api.GET('/me')).response.status).toBe(401);
});

test('an admin shortens the retention, within its bounds', async () => {
  renderPage(<RetentionPanel />);
  const panel = await screen.findByRole('region', { name: 'Periods' });
  await userEvent.click(await within(panel).findByRole('button', { name: 'Edit' }));
  const messages = await within(panel).findByLabelText('Keep messages (days)');
  await userEvent.clear(messages);
  await userEvent.type(messages, '30');
  const read = within(panel).getByLabelText('Keep read notifications (days)');
  await userEvent.clear(read);
  await userEvent.type(read, '400');
  await userEvent.click(within(panel).getByRole('button', { name: 'Save' }));
  expect(await within(panel).findByText(/Check the periods/)).toBeInTheDocument();
  await userEvent.clear(read);
  await userEvent.type(read, '20');
  await userEvent.click(within(panel).getByRole('button', { name: 'Save' }));
  expect(await within(panel).findByText('30 days')).toBeInTheDocument();
  expect((await api.GET('/retention')).data).toMatchObject({
    messageDays: 30,
    notificationReadDays: 20,
  });
});

test('a channel owner shortens the channel’s retention in its details', async () => {
  const channel = { id: 'c1', kind: 'public', role: 'owner' } as never;
  renderPage(<ChannelRetentionTab channel={channel} />);
  // 0 days would read as nothing kept.
  expect(await screen.findByText('None, as the workspace')).toBeInTheDocument();
  await userEvent.click(await screen.findByRole('button', { name: 'Edit' }));
  const days = await screen.findByLabelText('Keep messages (days)');
  await userEvent.clear(days);
  await userEvent.type(days, '7');
  await userEvent.click(screen.getByRole('button', { name: 'Save' }));
  expect(await screen.findAllByText('7 days')).toHaveLength(2);
});

test('an admin deletes another person after a confirmation', async () => {
  const bob = '0193a5d0-0000-7000-8000-000000000002';
  renderPage(<DeleteUserButton userId={bob} name="Bob" />);
  await userEvent.click(screen.getByRole('button', { name: 'Delete Bob' }));
  const dialog = await screen.findByRole('dialog', { name: 'Delete the account of Bob for good?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete account' }));
  await expect
    .poll(async () => (await api.GET('/users')).data?.items.some((u) => u.id === bob))
    .toBe(false);
});

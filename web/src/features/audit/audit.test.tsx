// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { Outlet } from '@tanstack/react-router';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import { createQueryClient } from '../../app/queryClient';
import { mockReleaseHelper } from '../assistant/mocks/assistants';
import { mockAccounts, resetIdentityMock } from '../identity/mocks/identity';
import { mockRealtime } from '../../mocks/realtime';
import { server } from '../../mocks/server';
import { chooseFilter } from '../../test/filters';
import { SignedInTopics } from '../../realtime/useTopic';
import { renderChat } from '../chat/testing';
import { mockAuditEntry } from './mocks/audit';
import { AuditPage } from './AuditPage';

test('an admin reads the audit log and narrows it by action', async () => {
  resetIdentityMock(true);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AuditPage />
    </QueryClientProvider>,
  );
  expect(await screen.findByText(/kept for 365 days/)).toBeInTheDocument();
  expect(within(screen.getByRole('table')).getByText('Sign-in failed')).toBeInTheDocument();
  // An entry of a feature that is gone keeps its label.
  expect(within(screen.getByRole('table')).getByText('Team mailbox connected')).toBeInTheDocument();
  expect(screen.getAllByRole('row')).toHaveLength(8);

  await chooseFilter('Action', 'Signed in');
  await waitFor(() => {
    expect(screen.getAllByRole('row')).toHaveLength(3);
  });
  expect(within(screen.getByRole('table')).queryByText('Sign-in failed')).not.toBeInTheDocument();
});

test('times are written as the reader’s region writes them', async () => {
  resetIdentityMock(true);
  vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['en-GB']);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AuditPage />
    </QueryClientProvider>,
  );
  expect((await screen.findAllByText(/^27 Nov 2026/)).length).toBeGreaterThan(0);
  vi.restoreAllMocks();
});

/** The page, and the actor of each audit read it sends, until stop. */
function renderRecordingActors() {
  const actors: (string | null)[] = [];
  const record = ({ request }: { request: Request }) => {
    const url = new URL(request.url);
    if (url.pathname.endsWith('/audit-events')) actors.push(url.searchParams.get('actor'));
  };
  server.events.on('request:start', record);
  render(
    <QueryClientProvider client={createQueryClient()}>
      <AuditPage />
    </QueryClientProvider>,
  );
  return {
    actors,
    stop: () => {
      server.events.removeListener('request:start', record);
    },
  };
}

test('an admin narrows the log to one account, found by name', async () => {
  resetIdentityMock(true);
  const { actors, stop } = renderRecordingActors();
  const who = await screen.findByRole('combobox', { name: 'Who' });
  await userEvent.type(who, 'Ada');
  await userEvent.click(await screen.findByRole('option', { name: /^Ada Admin </ }));
  const ada = mockAccounts()[0]?.id ?? '';
  await waitFor(() => {
    expect(actors).toContain(ada);
  });
  stop();
});

test('two assistants of the same name stay two choices', async () => {
  resetIdentityMock(true);
  const first = mockReleaseHelper();
  if (!first) throw new Error('no Release Helper');
  const { data: second } = await api.POST('/agents', {
    body: {
      runtime: 'hosted',
      displayName: first.displayName,
      owner: 'organization',
      hosted: { provider: first.provider, model: first.model },
    },
  });
  if (!second) throw new Error('no second assistant');
  const { actors, stop } = renderRecordingActors();
  await userEvent.type(await screen.findByRole('combobox', { name: 'Who' }), 'Release');
  const options = await screen.findAllByRole('option', { name: /^Release Helper \(agent / });
  expect(options).toHaveLength(2);
  const theSecond = screen.getByRole('option', { name: new RegExp(second.id.slice(-8)) });
  await userEvent.click(theSecond);
  await waitFor(() => {
    expect(actors).toContain(second.id);
  });
  expect(actors).not.toContain(first.id);
  stop();
});

test('a new entry shows while the log is open', async () => {
  resetIdentityMock(true);
  const ada = mockAccounts()[0]?.id ?? '';
  renderChat('/admin/audit', [{ path: '/admin/audit', component: AuditPage }], () => (
    <>
      <SignedInTopics me={ada} />
      <Outlet />
    </>
  ));
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`user:${ada}`);
  });
  const table = await screen.findByRole('table');
  expect(within(table).getAllByRole('row')).toHaveLength(8);
  mockAuditEntry(mockAccounts()[1]?.id ?? '', 'session.signed_in', 'sessions/s9');
  await waitFor(() => {
    expect(within(screen.getByRole('table')).getAllByRole('row')).toHaveLength(9);
  });
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import type { ReactNode } from 'react';

import { api } from '../../../api/client';
import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { resetIdentityMock } from '../../identity/mocks/identity';
import { server } from '../../../mocks/server';
import { resetWorkspaceMock } from '../mocks/workspace';
import { AppliedPreferences } from '../../people/preferences/AppliedPreferences';
import i18next from 'i18next';
import { WorkspaceAdminPage } from '../../identity/accounts/AdminPage';

function renderPage(page: ReactNode) {
  render(<QueryClientProvider client={createQueryClient()}>{page}</QueryClientProvider>);
}

beforeEach(() => {
  resetIdentityMock(true);
});

test('an admin renames the workspace and sets its language and time zone', async () => {
  renderPage(<WorkspaceAdminPage />);
  const general = await screen.findByRole('region', { name: 'Name and logo' });
  await userEvent.click(await within(general).findByRole('button', { name: 'Edit' }));
  const name = await within(general).findByLabelText('Name');
  await userEvent.clear(name);
  await userEvent.type(name, 'Acme');
  await userEvent.selectOptions(within(general).getByLabelText('Default language'), 'de');
  await userEvent.selectOptions(within(general).getByLabelText('Time zone'), 'Europe/Vienna');
  await userEvent.click(within(general).getByRole('button', { name: 'Save' }));
  expect(await within(general).findByText('Acme')).toBeInTheDocument();
  const { data } = await api.GET('/workspace');
  expect(data).toMatchObject({ name: 'Acme', defaultLanguage: 'de', timeZone: 'Europe/Vienna' });
});

test('an admin changes the logo with the name, and removes it the same way', async () => {
  renderPage(<WorkspaceAdminPage />);
  const png = new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], 'logo.png', {
    type: 'image/png',
  });
  const general = await screen.findByRole('region', { name: 'Name and logo' });
  expect(await within(general).findByText('No logo')).toBeInTheDocument();
  await userEvent.click(within(general).getByRole('button', { name: 'Edit' }));
  const input = general.querySelector<HTMLInputElement>('input[type=file]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, png);
  await userEvent.click(within(general).getByRole('button', { name: 'Save' }));
  expect(await within(general).findByRole('img', { name: 'The logo of Aiyori' })).toHaveAttribute(
    'src',
    expect.stringMatching(/^\/api\/v1\/workspace\/logo\?v=/),
  );

  await userEvent.click(within(general).getByRole('button', { name: 'Edit' }));
  await userEvent.click(within(general).getByRole('checkbox', { name: 'Remove logo' }));
  await userEvent.click(within(general).getByRole('button', { name: 'Save' }));
  expect(await within(general).findByText('No logo')).toBeInTheDocument();
});

test('an admin changes the rules within the server bounds', async () => {
  renderPage(<WorkspaceAdminPage />);
  const rules = await screen.findByRole('region', { name: 'Rules' });
  await userEvent.click(await within(rules).findByRole('button', { name: 'Edit' }));
  expect(screen.getByLabelText('Largest file (MB)')).toHaveAttribute('max', '25');
  const channels = await within(rules).findByRole('group', { name: 'Who may create channels' });
  await userEvent.click(within(channels).getByRole('radio', { name: 'Admins only' }));
  const edit = screen.getByLabelText('Editing allowed for (minutes)');
  await userEvent.clear(edit);
  await userEvent.type(edit, '15');
  await userEvent.click(screen.getByRole('checkbox', { name: /End-to-end encrypted channels/ }));
  const notify = screen.getByLabelText('Notify a whole channel (@channel) up to (members)');
  await userEvent.clear(notify);
  await userEvent.type(notify, '50');
  const polls = within(rules).getByRole('group', { name: 'Who may create polls' });
  await userEvent.click(within(polls).getByRole('radio', { name: 'Admins only' }));
  const options = screen.getByLabelText('Options per poll');
  expect(options).toHaveAttribute('max', '20');
  await userEvent.clear(options);
  await userEvent.type(options, '6');
  await userEvent.click(within(rules).getByRole('button', { name: 'Save' }));
  expect(await within(rules).findByText('For 15 minutes after posting')).toBeInTheDocument();
  const { data } = await api.GET('/workspace/settings');
  expect(data).toMatchObject({
    channelCreation: 'admins',
    editWindowMinutes: 15,
    notifyAllMembers: 50,
    encryptedChannels: true,
    pollCreation: 'admins',
    pollOptions: 6,
  });
});

test('an admin sets the channels’ default autonomy and holds every channel to propose', async () => {
  renderPage(<WorkspaceAdminPage />);
  const autonomy = await screen.findByRole('region', { name: 'Autonomy' });
  expect(within(autonomy).getByText('Act')).toBeInTheDocument();
  await userEvent.click(within(autonomy).getByRole('button', { name: 'Edit' }));
  const choice = within(autonomy).getByRole('group', { name: 'Default for channels' });
  // The workspace's hints speak of its channels, not of "here".
  expect(
    within(choice).getByText(/wait in the channel until a person there accepts/),
  ).toBeInTheDocument();
  expect(within(choice).queryByText(/\bhere\b/)).not.toBeInTheDocument();
  await userEvent.click(within(choice).getByRole('radio', { name: /^Propose/ }));
  await userEvent.click(within(autonomy).getByRole('checkbox', { name: /Hold every channel/ }));
  await userEvent.click(within(autonomy).getByRole('button', { name: 'Save' }));
  // The facts render again once the settings refetch.
  await waitFor(() => {
    expect(within(autonomy).getByText('Propose')).toBeInTheDocument();
  });
  const { data } = await api.GET('/workspace/settings');
  expect(data).toMatchObject({ defaultAutonomy: 'propose', autonomyHeld: true });
});

test('windows and sizes read as what they mean: 0 is always', async () => {
  renderPage(<WorkspaceAdminPage />);
  const rules = within(await screen.findByRole('region', { name: 'Rules' }));
  const fact = async (label: string) => (await rules.findByText(label)).nextElementSibling;
  expect(await fact('Editing one’s messages')).toHaveTextContent('Always');
  expect(await fact('Deleting one’s messages')).toHaveTextContent('Always');
});

test('a refused change is explained', async () => {
  server.use(
    http.patch('/workspace/settings', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Unprocessable Entity', status: 422 },
        { status: 422 },
      ),
    ),
  );
  renderPage(<WorkspaceAdminPage />);
  const general = await screen.findByRole('region', { name: 'Name and logo' });
  await userEvent.click(await within(general).findByRole('button', { name: 'Edit' }));
  await userEvent.type(within(general).getByLabelText('Name'), '!');
  await userEvent.click(within(general).getByRole('button', { name: 'Save' }));
  expect(await within(general).findByRole('alert')).toHaveTextContent('within the server’s bounds');
});

test('the statistics show counts per week', async () => {
  renderPage(<WorkspaceAdminPage />);
  const table = await screen.findByRole('table', { name: 'Use per week, newest first' });
  expect(within(table).getAllByRole('row')).toHaveLength(13);
  expect(screen.getByText('42 MB')).toBeInTheDocument();
});

test('reset leaves the workspace as a new server has it', async () => {
  resetWorkspaceMock({ name: 'Other' });
  resetWorkspaceMock();
  const { data } = await api.GET('/workspace');
  expect(data?.name).toBe('Aiyori');
});

test('a browser that asks for none of the languages gets the workspace default', async () => {
  const languages = vi.spyOn(navigator, 'languages', 'get').mockReturnValue(['fr-FR']);
  resetWorkspaceMock({ defaultLanguage: 'de' });
  renderPage(
    <AppliedPreferences hold={0}>
      <p>signed in</p>
    </AppliedPreferences>,
  );
  await waitFor(() => {
    expect(i18next.language).toBe('de');
  });
  expect(document.documentElement.lang).toBe('de');
  languages.mockReturnValue(['es']);
  await i18next.changeLanguage('en');
  languages.mockRestore();
});

test('an admin lets only tools of listed hosts connect over MCP', async () => {
  renderPage(<WorkspaceAdminPage />);
  const mcp = await screen.findByRole('region', { name: 'AI tools over MCP' });
  await userEvent.click(within(mcp).getByRole('button', { name: 'Edit' }));
  await userEvent.click(
    within(mcp).getByRole('radio', { name: 'Registered tools and listed hosts' }),
  );
  await userEvent.type(within(mcp).getByLabelText('Hosts'), 'claude.ai{Enter}desk.example.org');
  await userEvent.click(within(mcp).getByRole('checkbox', { name: /read for their owner/ }));
  await userEvent.click(within(mcp).getByRole('button', { name: 'Save' }));
  expect(await within(mcp).findByText('claude.ai, desk.example.org')).toBeInTheDocument();
  const { data } = await api.GET('/workspace/settings');
  expect(data).toMatchObject({
    mcpOAuth: 'hosts',
    mcpOAuthHosts: ['claude.ai', 'desk.example.org'],
    mcpOwnerReading: false,
  });
});

test('two admins changing different rules at once keep both changes', async () => {
  renderPage(<WorkspaceAdminPage />);
  const rules = await screen.findByRole('region', { name: 'Rules' });
  await userEvent.click(await within(rules).findByRole('button', { name: 'Edit' }));
  await api.PATCH('/workspace/settings', { body: { invitations: 'admins', pollOptions: 4 } });
  const edit = screen.getByLabelText('Editing allowed for (minutes)');
  await userEvent.clear(edit);
  await userEvent.type(edit, '15');
  await userEvent.click(within(rules).getByRole('button', { name: 'Save' }));
  expect(await within(rules).findByText('For 15 minutes after posting')).toBeInTheDocument();
  const { data } = await api.GET('/workspace/settings');
  expect(data).toMatchObject({ invitations: 'admins', pollOptions: 4, editWindowMinutes: 15 });
});

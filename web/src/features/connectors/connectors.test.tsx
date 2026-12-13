// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { renderChat } from '../chat/testing';
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../api/client';
import { http } from '../../mocks/http';
import { server } from '../../mocks/server';
import { openNew, openRecord } from '../../test/dialogs';
import { renderRoutes } from '../../test/routes';
import { mockAccounts, resetIdentityMock } from '../identity/mocks/identity';
import {
  mockConnectGoogle,
  mockEnableGoogle,
  mockPendingSignIns,
  resetConnectorMock,
} from './mocks/connectors';
import { useTopic } from '../../realtime/useTopic';
import { ConnectorCallbackPage } from './ConnectorCallback';
import { MyConnectorsPage, OrganizationConnectorsPage } from './ConnectorsPage';
import { OrganizationSkillsPage } from '../assistant/skills/SkillsPage';

/** The caller's own topic, which the shell follows. */
function MyTopic() {
  useTopic(`user:${mockAccounts()[0]?.id ?? ''}`);
  return null;
}

/** Renders pages one below the other in a router, signed in as Ada. */
function renderPages(...pages: (() => React.ReactNode)[]) {
  resetConnectorMock();
  return renderChat('/', [
    {
      path: '/',
      component: () => (
        <>
          <MyTopic />
          {pages.map((Page, i) => (
            <Page key={i} />
          ))}
        </>
      ),
    },
  ]);
}

/** The callback page and the settings' connectors at path, as the browser
 * comes back to it, on the mocks as they are. */
function renderAppAt(path: string) {
  window.history.replaceState({}, '', path);
  return mountApp(path);
}

/** The app at path, on the browser's address and history entry as they
 * are: the page mounting again. */
function mountApp(path: string) {
  return renderRoutes(
    path,
    { '/connectors/callback': ConnectorCallbackPage, '/settings/connectors': MyConnectorsPage },
    <MyTopic />,
  );
}

/** Ada starts signing in to Drive; where the authorization server sends
 * her back. */
async function startDriveSignIn() {
  resetIdentityMock(true);
  const servers = await api.GET('/connector-servers');
  const drive = servers.data?.items.find((s) => s.name === 'drive');
  const started = await api.POST('/connector-connections/sign-in', {
    body: { serverId: drive?.id ?? '', side: 'person' },
  });
  const back = new URL(started.data?.url ?? '');
  return back;
}

test('an admin adds a server to the catalog, binds one to the organization, and its imported skill waits for approval', async () => {
  renderPages(OrganizationConnectorsPage, OrganizationSkillsPage);
  expect(await screen.findByRole('heading', { name: 'Drive' })).toBeInTheDocument();
  const add = await openNew('Add server');
  await userEvent.type(add.getByLabelText('Title'), 'Calendar');
  await userEvent.type(add.getByLabelText(/^Name/), 'calendar');
  await userEvent.type(
    add.getByLabelText('Server address (https)'),
    'https://calendar.example/mcp',
  );
  await userEvent.click(add.getByRole('button', { name: 'Add server' }));
  expect(await screen.findByRole('heading', { name: 'Calendar' })).toBeInTheDocument();

  const connectors = screen.getAllByRole('tablist')[0];
  if (!connectors) throw new Error('no tabs');
  await userEvent.click(within(connectors).getByRole('tab', { name: 'Organization' }));
  const bind = await openNew('Add connector');
  await userEvent.click(bind.getByRole('button', { name: 'Add connector' }));
  const drive = await openRecord('Drive', screen.getAllByRole('tabpanel')[0]);
  await userEvent.click(await drive.findByRole('button', { name: 'Import skills of Drive' }));
  expect(await drive.findByText('1 skill imported')).toBeInTheDocument();
  await userEvent.click(drive.getByRole('button', { name: 'Close' }));

  const skill = await openRecord('drive-guide');
  expect(skill.getByText('From a connector')).toBeInTheDocument();
  expect(skill.getByText('Waiting for approval')).toBeInTheDocument();
  expect(
    skill.queryByRole('button', { name: 'Upload new files for drive-guide' }),
  ).not.toBeInTheDocument();
});

test("an admin lets channels use the organization's sign-in for one server", async () => {
  renderPages(OrganizationConnectorsPage);
  const drive = await openRecord('Drive');
  const allow = await drive.findByRole('switch', {
    name: /Channels may use the organization's sign-in/,
  });
  expect(allow).not.toBeChecked();
  expect(drive.getByText('Each channel needs its own sign-in.')).toBeInTheDocument();
  await userEvent.click(allow);
  expect(await drive.findByRole('switch', { checked: true })).toBeInTheDocument();
  const servers = await api.GET('/connector-servers');
  expect(servers.data?.items.find((s) => s.name === 'drive')?.channelsUseOrganization).toBe(true);
});

test('a person comes back from the authorization server, the sign-in finishes once and is listed as theirs', async () => {
  const back = await startDriveSignIn();
  expect(back.pathname).toBe('/connectors/callback');

  const router = renderAppAt(`${back.pathname}${back.search}`);
  expect(await screen.findByText('Connected to Drive.')).toBeInTheDocument();
  // The code does not stay in the address.
  expect(window.location.search).toBe('');
  await userEvent.click(screen.getByRole('link', { name: 'Back to the connectors' }));
  expect(router.state.location.pathname).toBe('/settings/connectors');
  const mine = await screen.findByRole('region', { name: 'Your sign-ins' });
  expect(await within(mine).findByText('Connected')).toBeInTheDocument();
  expect(within(mine).getByRole('button', { name: 'Disconnect Drive' })).toBeInTheDocument();
});

test('the page mounting again waits for the one finish and a load without an answer calls nothing', async () => {
  const back = await startDriveSignIn();
  const finish = vi.spyOn(api, 'POST');
  const first = renderAppAt(`${back.pathname}${back.search}`);
  first.unmount();
  mountApp(back.pathname);
  expect(await screen.findByText('Connected to Drive.')).toBeInTheDocument();
  expect(finish).toHaveBeenCalledTimes(1);
  cleanup();

  finish.mockClear();
  renderAppAt('/connectors/callback');
  expect(
    await screen.findByText(
      'There is nothing to finish here. Your connections are under Settings → Connectors.',
    ),
  ).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Back to the connectors' })).toBeInTheDocument();
  expect(finish).not.toHaveBeenCalled();
  finish.mockRestore();
});

test('an answer the sign-in does not know is refused with the reason', async () => {
  resetIdentityMock(true);
  renderAppAt('/connectors/callback?state=forged&code=x&iss=https%3A%2F%2Fauth.example');
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'The sign-in failed or expired. Start it again.',
  );
});

test('a person enters the credential of an outside agent in a dialog, and it is never shown again', async () => {
  renderPages(MyConnectorsPage);
  const mine = await screen.findByRole('region', { name: 'Your sign-ins' });
  await userEvent.click(
    await within(mine).findByRole('button', { name: 'Connect Travel with a credential' }),
  );
  const dialog = await screen.findByRole('dialog', { name: 'Credential for Travel' });
  await userEvent.type(within(dialog).getByLabelText('Credential'), 'agent-key');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save credential' }));
  expect(await within(mine).findByText(/^Connected with a credential since/)).toBeInTheDocument();
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
  expect(screen.queryByDisplayValue('agent-key')).not.toBeInTheDocument();
  expect(
    within(mine).getByRole('button', { name: 'Replace the credential of Travel' }),
  ).toBeInTheDocument();
});

test('an admin adds an outside agent, which takes a credential and no OAuth', async () => {
  renderPages(OrganizationConnectorsPage);
  await screen.findByRole('heading', { name: 'Drive' });
  const add = await openNew('Add server');
  await userEvent.selectOptions(add.getByLabelText('Kind'), 'a2a');
  const auth = add.getByLabelText('Sign-in');
  expect(auth).toHaveValue('token');
  expect(
    within(auth).queryByRole('option', { name: 'Signs in with OAuth' }),
  ).not.toBeInTheDocument();
  await userEvent.type(add.getByLabelText('Title'), 'Booking');
  await userEvent.type(add.getByLabelText(/^Name/), 'booking');
  await userEvent.type(add.getByLabelText(/^Server address/), 'https://booking.example');
  await userEvent.click(add.getByRole('button', { name: 'Add server' }));
  expect(await screen.findByRole('heading', { name: 'Booking' })).toBeInTheDocument();
  const servers = await api.GET('/connector-servers');
  const booking = servers.data?.items.find((s) => s.name === 'booking');
  expect(booking?.kind).toBe('a2a');
  expect(booking?.auth).toBe('token');
});

test('Google is built into Aiyori: an admin turns it off, never removes it', async () => {
  renderPages(OrganizationConnectorsPage);
  expect(await screen.findByText('Built into Aiyori')).toBeInTheDocument();
  const google = await openRecord('Google');
  expect(google.queryByRole('button', { name: /^Delete/ })).not.toBeInTheDocument();
  await userEvent.click(await google.findByRole('switch', { name: /People may connect Google/ }));
  expect(await google.findByRole('switch', { checked: false })).toBeInTheDocument();
  const servers = await api.GET('/connector-servers');
  expect(servers.data?.items.find((s) => s.name === 'google')?.enabled).toBe(false);
});

test('a person adds a Google account with what Aiyori may use, and comes back to the settings', async () => {
  resetIdentityMock(true);
  resetConnectorMock();
  renderAppAt('/settings/connectors');
  const add = await openNew('Add Google account');
  expect(add.getByRole('checkbox', { name: 'Send mail from your Gmail' })).not.toBeChecked();
  await userEvent.click(add.getByRole('checkbox', { name: 'Drafts in Gmail' }));
  await userEvent.click(
    add.getByRole('checkbox', { name: 'Create, change and delete your events' }),
  );
  await userEvent.click(add.getByRole('button', { name: 'Continue to Google' }));
  await waitFor(() => {
    expect(mockPendingSignIns()).toHaveLength(1);
  });
  expect(mockPendingSignIns()[0]).toMatchObject({
    side: 'person',
    accesses: ['calendar', 'calendarDetails', 'calendarWrite', 'drive', 'personalMail'],
    returnTo: '/settings/connectors',
  });
});

test('a person with two Google accounts turns an access off and asks Google for another', async () => {
  resetIdentityMock(true);
  resetConnectorMock();
  mockConnectGoogle(['calendar', 'drive']);
  mockConnectGoogle(['personalMail']);
  renderAppAt('/settings/connectors');
  const work = await screen.findByRole('heading', { name: 'ada@example.org' });
  expect(screen.getByRole('heading', { name: 'ada@example.net' })).toBeInTheDocument();
  const card = within(work.closest('article') ?? document.body);
  await userEvent.click(card.getByRole('switch', { name: /Drive/ }));
  await waitFor(async () => {
    const list = await api.GET('/connector-connections', { params: { query: { side: 'person' } } });
    expect(list.data?.items.find((c) => c.account === 'ada@example.org')?.accesses).toEqual([
      'calendar',
    ]);
  });
  await userEvent.click(
    card.getByRole('button', { name: 'Allow Your Gmail, read for you for ada@example.org' }),
  );
  await waitFor(() => {
    expect(mockPendingSignIns()[0]).toMatchObject({
      accesses: ['personalMail'],
      account: 'ada@example.org',
    });
  });
});

test('Google turned off by an admin leaves a person nothing to add', async () => {
  resetIdentityMock(true);
  resetConnectorMock();
  mockEnableGoogle(false);
  renderAppAt('/settings/connectors');
  expect(await screen.findByText('Google is turned off')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add Google account' })).not.toBeInTheDocument();
});

// While the catalog loads the Google panel shows that it loads, and when
// the catalog cannot be read, the error, never nothing.
test('the Google panel shows its loading state, then the error of a catalog that did not load', async () => {
  resetIdentityMock(true);
  resetConnectorMock();
  let answer = () => {};
  const answered = new Promise<void>((resolve) => {
    answer = resolve;
  });
  server.use(
    http.get('/connector-servers', async ({ response }) => {
      await answered;
      return response('default').json(
        { type: 'about:blank', title: 'Internal Server Error', status: 500 },
        { status: 500 },
      );
    }),
  );
  renderAppAt('/settings/connectors');
  const panel = await screen.findByRole('region', { name: 'Google' });
  expect(within(panel).getByRole('status', { name: 'Loading' })).toBeInTheDocument();
  answer();
  await waitFor(() => {
    expect(screen.getByRole('region', { name: 'Google' })).toHaveTextContent(
      'Something went wrong. Please try again.',
    );
  });
});

test('coming back from Google goes back to the page the sign-in started on', async () => {
  resetIdentityMock(true);
  const servers = await api.GET('/connector-servers');
  const google = servers.data?.items.find((s) => s.name === 'google');
  const started = await api.POST('/connector-connections/sign-in', {
    body: {
      serverId: google?.id ?? '',
      side: 'person',
      accesses: [],
      returnTo: '/settings/connectors',
    },
  });
  const back = new URL(started.data?.url ?? '');
  const router = renderAppAt(`${back.pathname}${back.search}`);
  await waitFor(() => {
    expect(router.state.location.pathname).toBe('/settings/connectors');
  });
  expect(await screen.findByRole('heading', { name: 'ada@example.org' })).toBeInTheDocument();
});

test('a person adds their own Google app, sees the redirect URI to register, and connects a private account with it', async () => {
  resetIdentityMock(true);
  resetConnectorMock(true);
  renderAppAt('/settings/connectors');
  const add = await openNew('Add app', 'Add your own Google app');
  const copy = add.getByRole('button', { name: 'Copy the redirect URI' });
  expect(copy.parentElement?.textContent).toContain(
    `${window.location.origin}/connectors/callback`,
  );
  await userEvent.type(add.getByLabelText('Client ID'), '123-abc.apps.googleusercontent.com');
  await userEvent.type(add.getByLabelText(/Client secret/), 'GOCSPX-secret');
  await userEvent.click(add.getByRole('button', { name: 'Save' }));
  expect(
    await screen.findByRole('heading', { name: '123-abc.apps.googleusercontent.com' }),
  ).toBeInTheDocument();
  expect(screen.queryByText('GOCSPX-secret')).not.toBeInTheDocument();
  const account = await openNew('Add Google account');
  await userEvent.click(account.getByRole('radio', { name: /Your own: 123-abc/ }));
  await userEvent.click(account.getByRole('button', { name: 'Continue to Google' }));
  await waitFor(() => {
    expect(mockPendingSignIns()).toHaveLength(1);
  });
  expect(mockPendingSignIns()[0]?.appId).toMatch(/^0193/);
});

test('an admin decides whether people may use their own Google apps', async () => {
  renderPages(OrganizationConnectorsPage);
  const google = await openRecord('Google');
  // Google's own words: a private Gmail is such an account.
  const own = await google.findByRole('switch', { name: /People may use their own Google apps/ });
  expect(own).toHaveAccessibleDescription(/such as a private Gmail/);
  await userEvent.click(own);
  await waitFor(async () => {
    const servers = await api.GET('/connector-servers');
    expect(servers.data?.items.find((s) => s.name === 'google')?.ownApps).toBe(false);
  });
});

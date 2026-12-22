// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
} from '@tanstack/react-router';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import type { ReactNode } from 'react';

import { createQueryClient } from '../../app/queryClient';
import { http } from '../../mocks/http';
import { problem } from '../../mocks/problem';
import { mockAccounts, mockManage, mockMe, resetIdentityMock } from './mocks/identity';
import { resetInvitationMock } from './mocks/invitations';
import { mockRealtime } from '../../mocks/realtime';
import { SignedInTopics } from '../../realtime/useTopic';
import type { components } from '../../api/schema.gen';
import { openNew, openRecord } from '../../test/dialogs';
import { mockDemoMode, mockSsoOnlyMode } from './mocks/signOn';
import { server } from '../../mocks/server';
import { PeopleAdminPage } from './accounts/AdminPage';
import { DevicesPage } from './devices/DevicesPage';
import { JoinPage } from './signin/JoinPage';
import { ceremonies, PasskeyCancelled } from './webauthn';
import { forgetAfterSignIn, rememberAfterSignIn } from './afterSignIn';
import { SignInPage } from './signin/SignInPage';
import { ErrorText } from '../../ui/ErrorText';
import { ProblemError } from '../../api/problem';
import { SignOnAdminPage } from './signon/SignOnAdmin';

type Session = components['schemas']['Session'];

// The browser's passkey dialogs, played by the test.
const passkey = { createPasskey: vi.fn(), getPasskey: vi.fn() };
Object.assign(ceremonies, passkey);

// Renders page at path, with "/" as the page signed-in people land on.
function renderAt(page: () => ReactNode, path: string, route = path) {
  const root = createRootRoute();
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: [path] }),
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: route, component: page }),
      createRoute({ getParentRoute: () => root, path: '/', component: () => <p>home</p> }),
    ]),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

test('signing in with a passkey leads home', async () => {
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  renderAt(SignInPage, '/sign-in');
  await userEvent.click(await screen.findByRole('button', { name: 'Sign in with a passkey' }));
  expect(await screen.findByText('home')).toBeInTheDocument();
});

test('a sign-in page offers the demo only on a demo instance', async () => {
  renderAt(SignInPage, '/sign-in');
  expect(await screen.findByRole('button', { name: 'Sign in with a passkey' })).toBeInTheDocument();
  expect(screen.queryByRole('heading', { name: 'Try the demo' })).not.toBeInTheDocument();
});

test('on a demo instance one click starts a visit', async () => {
  mockDemoMode(true);
  renderAt(SignInPage, '/sign-in');
  expect(await screen.findByRole('region', { name: 'Try the demo' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Start the demo' }));
  expect(await screen.findByText('home')).toBeInTheDocument();
});

test('a closed passkey dialog says what to do', async () => {
  passkey.getPasskey.mockRejectedValue(new PasskeyCancelled());
  renderAt(SignInPage, '/sign-in');
  await userEvent.click(await screen.findByRole('button', { name: 'Sign in with a passkey' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('The passkey dialog was closed');
});

test('a passkey the server does not accept is explained as such at sign-in', async () => {
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  server.use(
    http.post('/login', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Bad Request', status: 400 },
        { status: 400 },
      ),
    ),
  );
  renderAt(SignInPage, '/sign-in');
  await userEvent.click(await screen.findByRole('button', { name: 'Sign in with a passkey' }));
  const alert = await screen.findByRole('alert');
  expect(alert).toHaveTextContent('the passkey was not accepted');
  expect(alert).not.toHaveTextContent('invitation');
});

test('a request not accepted elsewhere reads as such, not as a passkey', () => {
  render(<ErrorText error={new ProblemError(400, 'Bad Request')} />);
  expect(screen.getByRole('alert')).toHaveTextContent('That request was not accepted');
});

test('joining needs the invitation link', async () => {
  window.location.hash = '';
  renderAt(JoinPage, '/join');
  expect(await screen.findByRole('alert')).toHaveTextContent('needs the link from your invitation');
});

// Opens the invitation link with the hash and joins as Ada with a new passkey.
async function join(hash: string) {
  window.location.hash = hash;
  passkey.createPasskey.mockResolvedValue({ id: 'credential' });
  renderAt(JoinPage, '/join');
  await userEvent.type(await screen.findByLabelText('Your name'), 'Ada');
  await userEvent.click(screen.getByRole('button', { name: 'Create passkey and join' }));
}

test('a used or unknown invitation is explained', async () => {
  window.location.hash = '#used-up';
  renderAt(JoinPage, '/join');
  expect(await screen.findByRole('alert')).toHaveTextContent('This invitation is no longer valid');
  expect(screen.queryByLabelText('Your name')).not.toBeInTheDocument();
});

// Under SSO only an invitation offers no passkey, only the providers
// (getInviteOptions), or says whom to ask.
test('under SSO only an invitation is accepted only through a provider', async () => {
  resetIdentityMock(true);
  mockSsoOnlyMode(true);
  window.location.hash = '#mock-invite';
  renderAt(JoinPage, '/join');
  expect(await screen.findByRole('button', { name: /Example SSO/ })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Create passkey and join' })).not.toBeInTheDocument();
  expect(
    screen.getByText('Sign in with your organization to accept the invitation.'),
  ).toBeInTheDocument();
});

test('an invitation no provider accepts says whom to ask', async () => {
  resetIdentityMock(true);
  mockSsoOnlyMode(true);
  server.use(
    http.post('/invites/options', ({ response }) =>
      response(200).json({ providers: [], passkey: false }),
    ),
  );
  window.location.hash = '#mock-invite';
  renderAt(JoinPage, '/join');
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Please contact the admin who sent it.',
  );
  expect(screen.queryByRole('button', { name: /Example SSO/ })).not.toBeInTheDocument();
});

test('an invitation whose options failed to load offers to try again', async () => {
  resetIdentityMock(true);
  server.use(
    http.post('/invites/options', ({ response }) =>
      response('default').json(problem(503), { status: 503 }),
    ),
  );
  window.location.hash = '#mock-invite';
  renderAt(JoinPage, '/join');
  expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument();
  expect(screen.queryByText(/This invitation is no longer valid/)).not.toBeInTheDocument();
});

test('joining with the invitation creates a passkey and leads home', async () => {
  await join('#mock-invite');
  expect(await screen.findByText('home')).toBeInTheDocument();
  expect(passkey.createPasskey).toHaveBeenCalledWith(
    expect.objectContaining({
      authenticatorSelection: { residentKey: 'required', userVerification: 'required' },
    }),
  );
});

test('another device can be signed out', async () => {
  resetIdentityMock(true);
  renderAt(DevicesPage, '/settings/devices');
  expect(await screen.findByText('Firefox on Linux')).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Sign out Safari on iPhone' }));
  expect(await screen.findByText('Firefox on Linux')).toBeInTheDocument();
  expect(screen.queryByText('Safari on iPhone')).not.toBeInTheDocument();
});

// Signing out ends the session and has the server reconnect the account's
// other connections (identity.WithSessionsEnded); its session.ended can
// pass while they reconnect, so the reconnect itself refetches the list.
test('a device signed out elsewhere leaves the list once realtime reconnects', async () => {
  resetIdentityMock(true);
  const [ada] = mockAccounts();
  if (!ada) throw new Error('no mock account');
  renderAt(
    () => (
      <>
        <SignedInTopics me={ada.id} />
        <DevicesPage />
      </>
    ),
    '/settings/devices',
  );
  expect(await screen.findByText('Safari on iPhone')).toBeInTheDocument();
  const { items } = (await (await fetch('/api/v1/me/sessions')).json()) as { items: Session[] };
  const [here] = items;
  server.use(
    http.get('/me/sessions', ({ response }) => response(200).json({ items: here ? [here] : [] })),
  );
  mockRealtime.emit(`user:${ada.id}`, { type: 'resync' });
  await waitFor(() => {
    expect(screen.queryByText('Safari on iPhone')).not.toBeInTheDocument();
  });
  expect(screen.getByText('Firefox on Linux')).toBeInTheDocument();
});

function openPeople() {
  renderAt(PeopleAdminPage, '/admin/people');
}

test('an admin invites several people at once, by mail, with a reason for each row that failed', async () => {
  resetIdentityMock(true);
  openPeople();
  const form = await openNew('Invite people');
  await userEvent.type(
    form.getByLabelText('Email addresses'),
    'carol@example.org\nnot an address\ndan@example.org, admin\nbob@example.org\nada@example.org, admin',
  );
  await userEvent.click(form.getByRole('button', { name: 'Create 5 invitations' }));
  expect(await form.findAllByText('Invitation created')).toHaveLength(3);
  expect(form.getAllByText('not invited')).toHaveLength(2);
  // Each link went by mail, Bob's as a recovery of his account: none here.
  expect(
    form.getAllByText(
      'Goes by mail to this address. You do not see this link; Pending invitations shows whether the mail arrived.',
    ),
  ).toHaveLength(3);
  expect(form.queryByRole('button', { name: 'Copy' })).not.toBeInTheDocument();
  await userEvent.click(form.getByRole('button', { name: 'Done' }));
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Invite people' })).toHaveFocus();
  });
});

test('a refused invitation says why, by its reason', async () => {
  resetIdentityMock(true);
  const refused = (email: string, status: number, reason: 'mailFailed' | 'accountDisabled') => ({
    email,
    problem: { type: 'about:blank', title: 'Refused', status, reason },
  });
  server.use(
    http.post('/invites', ({ response }) =>
      response(200).json({
        items: [
          refused('bob@example.org', 409, 'mailFailed'),
          refused('carla@example.org', 422, 'accountDisabled'),
        ],
      }),
    ),
  );
  openPeople();
  const form = await openNew('Invite people');
  await userEvent.type(
    form.getByLabelText('Email addresses'),
    'bob@example.org\ncarla@example.org',
  );
  await userEvent.click(form.getByRole('button', { name: 'Create 2 invitations' }));
  expect(
    await form.findByText('The mail could not be sent just now. Please try again later.'),
  ).toBeInTheDocument();
  expect(
    form.getByText('The account is disabled. Enable it first, then send the invitation again.'),
  ).toBeInTheDocument();
});

test('an admin changes a role and disables an account, never their own', async () => {
  resetIdentityMock(true);
  openPeople();
  const bob = await openRecord('Bob');
  await userEvent.selectOptions(bob.getByLabelText('Role of Bob'), 'admin');
  await waitFor(() => {
    expect(bob.getByLabelText('Role of Bob')).toHaveValue('admin');
  });
  await userEvent.click(bob.getByRole('button', { name: 'Disable Bob' }));
  expect(await bob.findByRole('button', { name: 'Enable Bob' })).toBeInTheDocument();
  await userEvent.click(bob.getByRole('button', { name: 'Close' }));
  const ada = await openRecord('Ada Admin');
  expect(ada.getByLabelText('Role of Ada Admin')).toBeDisabled();
  expect(ada.getByText(/This is your own account/)).toBeInTheDocument();
  expect(ada.queryByRole('button', { name: 'Disable Ada Admin' })).not.toBeInTheDocument();
});

test('the people list marks an address nobody confirmed', async () => {
  resetIdentityMock(true);
  openPeople();
  await openRecord('Ada Admin');
  expect(screen.queryByText(/address not confirmed/)).not.toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Close' }));
  await userEvent.type(screen.getByRole('searchbox', { name: 'Search accounts' }), 'devika');
  expect(await screen.findByText(/address not confirmed/)).toBeInTheDocument();
});

test('an admin changes a person’s name and title', async () => {
  resetIdentityMock(true);
  openPeople();
  const bob = await openRecord('Bob');
  await userEvent.click(bob.getByRole('button', { name: 'Edit' }));
  const name = bob.getByRole('textbox', { name: /^Name/ });
  await userEvent.clear(name);
  await userEvent.type(name, '  Bob Builder ');
  const title = bob.getByRole('textbox', { name: /^Title/ });
  await userEvent.clear(title);
  await userEvent.type(title, 'Site lead');
  await userEvent.click(bob.getByRole('button', { name: 'Save' }));
  const renamed = within(await screen.findByRole('dialog', { name: 'Bob Builder' }));
  expect(await renamed.findByText('Site lead')).toBeInTheDocument();
  const profile = (await (
    await fetch(`/api/v1/users/${mockAccounts()[1]?.id ?? ''}/profile`)
  ).json()) as {
    displayName: string;
  };
  expect(profile.displayName).toBe('Bob Builder');
});

test('only what the admin edited is sent, and nothing when nothing changed', async () => {
  resetIdentityMock(true);
  const sent: unknown[] = [];
  const record = ({ request }: { request: Request }) => {
    if (request.method === 'PATCH' && request.url.endsWith('/profile'))
      void request
        .clone()
        .json()
        .then((body) => sent.push(body));
  };
  server.events.on('request:start', record);
  try {
    openPeople();
    const bob = await openRecord('Bob');
    await userEvent.click(bob.getByRole('button', { name: 'Edit' }));
    await userEvent.click(bob.getByRole('button', { name: 'Save' }));
    expect(await bob.findByRole('button', { name: 'Edit' })).toBeInTheDocument();
    expect(sent).toEqual([]);
    await userEvent.click(bob.getByRole('button', { name: 'Edit' }));
    const title = bob.getByRole('textbox', { name: /^Title/ });
    await userEvent.clear(title);
    await userEvent.type(title, 'Staff engineer');
    await userEvent.click(bob.getByRole('button', { name: 'Save' }));
    expect(await bob.findByText('Staff engineer')).toBeInTheDocument();
    expect(sent).toEqual([{ title: 'Staff engineer' }]);
  } finally {
    server.events.removeListener('request:start', record);
  }
});

test('a disabled account’s name and title are not changed', async () => {
  resetIdentityMock(true);
  openPeople();
  const bob = await openRecord('Bob');
  await userEvent.click(bob.getByRole('button', { name: 'Disable Bob' }));
  expect(await bob.findByRole('button', { name: 'Enable Bob' })).toBeInTheDocument();
  expect(bob.queryByRole('heading', { name: 'Name and title of Bob' })).not.toBeInTheDocument();
  expect(bob.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
  expect(bob.queryByText('Title')).not.toBeInTheDocument();
  const answer = await fetch(`/api/v1/users/${mockAccounts()[1]?.id ?? ''}/profile`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ title: 'Boss' }),
  });
  expect(answer.status).toBe(404);
});

test('a name the identity provider manages is not edited here', async () => {
  resetIdentityMock(true);
  const [, bob, carla] = mockAccounts();
  mockManage(bob?.id ?? '', 'Okta');
  mockManage(carla?.id ?? '', 'Entra ID', true);
  openPeople();
  const managed = await openRecord('Bob');
  expect(managed.getByText('Okta manages the name; change it there.')).toBeInTheDocument();
  await userEvent.click(managed.getByRole('button', { name: 'Edit' }));
  expect(managed.queryByRole('textbox', { name: /^Name/ })).not.toBeInTheDocument();
  expect(managed.getByRole('textbox', { name: /^Title/ })).toBeInTheDocument();
  await userEvent.click(managed.getByRole('button', { name: 'Close' }));
  const both = await openRecord('Carla Reyes');
  expect(
    both.getByText('Entra ID manages the name and title; change them there.'),
  ).toBeInTheDocument();
  expect(both.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
});

test('an invitation that would change a role is explained', async () => {
  resetIdentityMock(true);
  server.use(
    http.post('/invites', ({ response }) =>
      response('default').json(
        { type: 'about:blank', title: 'Unprocessable Entity', status: 422 },
        { status: 422 },
      ),
    ),
  );
  openPeople();
  const form = await openNew('Invite people');
  await userEvent.type(form.getByLabelText('Email addresses'), 'bob@example.org');
  await userEvent.click(form.getByRole('button', { name: 'Create 1 invitation' }));
  expect(await form.findByRole('alert')).toHaveTextContent('must name the account’s current role');
});

test('an invitation past the daily limit says to go on tomorrow', async () => {
  resetIdentityMock(true);
  server.use(
    http.post('/invites', ({ response }) =>
      response(200).json({
        items: [
          {
            email: 'bob@example.org',
            problem: { type: 'about:blank', title: 'Too Many Requests', status: 429 },
          },
        ],
      }),
    ),
  );
  openPeople();
  const form = await openNew('Invite people');
  await userEvent.type(form.getByLabelText('Email addresses'), 'bob@example.org');
  await userEvent.click(form.getByRole('button', { name: 'Create 1 invitation' }));
  expect(await form.findByText(/try again tomorrow or ask an admin/)).toBeInTheDocument();
});

test('the sign-in page offers each single sign-on provider and explains a refusal', async () => {
  window.history.replaceState({}, '', '/sign-in?signOn=unverified');
  renderAt(SignInPage, '/sign-in');
  expect(
    await screen.findByRole('button', { name: 'Sign in with Example SSO' }),
  ).toBeInTheDocument();
  expect(screen.getByRole('alert')).toHaveTextContent(
    'Your organization did not confirm this address',
  );
  window.history.replaceState({}, '', '/');
});

test('an admin adds an Entra ID provider, is told the tenant must be its ID, and gets the URLs to register', async () => {
  resetIdentityMock(true);
  renderAt(SignOnAdminPage, '/admin/sign-on');
  expect(await screen.findByText('https://login.example.org')).toBeInTheDocument();
  const form = await openNew('Add provider');
  await userEvent.click(form.getByRole('radio', { name: /Microsoft Entra ID/ }));
  expect(form.queryByLabelText('Issuer')).not.toBeInTheDocument();
  await userEvent.type(form.getByLabelText('Name'), 'Corp');
  await userEvent.type(form.getByLabelText('Tenant ID'), 'common');
  await userEvent.type(form.getByLabelText('Client ID'), 'chat');
  await userEvent.type(
    form.getByLabelText('Create accounts for these e-mail domains'),
    'Corp.example',
  );
  await userEvent.click(form.getByRole('button', { name: 'Save provider' }));
  expect(await form.findByRole('alert')).toHaveTextContent('the tenant ID a GUID');
  await userEvent.clear(form.getByLabelText('Tenant ID'));
  await userEvent.type(form.getByLabelText('Tenant ID'), tenant);
  await userEvent.click(form.getByRole('button', { name: 'Save provider' }));
  const dialog = await screen.findByRole('dialog', { name: /Corp/ });
  const corp = within(dialog);
  expect(
    corp.getAllByText(`https://login.microsoftonline.com/${tenant}/v2.0`).length,
  ).toBeGreaterThan(0);
  expect(corp.getByText('corp.example')).toBeInTheDocument();
  expect(dialog).toHaveTextContent(/\/api\/v1\/sign-on\/providers\/[^/]+\/callback/);
  // Entra sends no logout: only the redirect URL is to copy.
  expect(dialog).not.toHaveTextContent(/\/logout/);
  expect(corp.getAllByRole('button', { name: 'Copy' })).toHaveLength(1);
  await userEvent.click(corp.getByRole('button', { name: 'Edit' }));
  expect(corp.queryByLabelText('Tenant ID')).not.toBeInTheDocument();
  expect(corp.getByText(/add a new provider/)).toBeInTheDocument();
});

const tenant = '0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55';

test('an admin adds a SAML provider in two steps: its URLs first, then its metadata', async () => {
  resetIdentityMock(true);
  renderAt(SignOnAdminPage, '/admin/sign-on');
  const form = await openNew('Add provider');
  await userEvent.click(form.getByRole('radio', { name: /SAML 2.0/ }));
  expect(form.queryByLabelText('Client ID')).not.toBeInTheDocument();
  expect(form.queryByLabelText('Metadata URL')).not.toBeInTheDocument();
  await userEvent.type(form.getByLabelText('Name'), 'Okta');
  await userEvent.click(form.getByRole('checkbox', { name: /verifies e-mail addresses/ }));
  await userEvent.click(form.getByRole('button', { name: 'Save provider' }));
  const dialog = await screen.findByRole('dialog', { name: /Okta/ });
  const okta = within(dialog);
  expect(okta.getByText(/Waiting for the identity provider/)).toBeInTheDocument();
  expect(dialog).toHaveTextContent(/\/saml\/acs/);
  expect(dialog).toHaveTextContent(/\/saml\/metadata/);
  expect(okta.getAllByRole('button', { name: 'Copy' })).toHaveLength(3);
  expect(okta.queryByText('Client secret')).not.toBeInTheDocument();
  await userEvent.click(okta.getByRole('button', { name: 'Edit' }));
  await userEvent.type(okta.getByLabelText('Metadata URL'), 'https://idp.example.com/app/metadata');
  await userEvent.click(okta.getByRole('button', { name: 'Save provider' }));
  expect((await okta.findAllByText('https://idp.example.com/metadata')).length).toBeGreaterThan(0);
  expect(okta.queryByText(/Waiting for the identity provider/)).not.toBeInTheDocument();
});

test('the SAML of Microsoft Entra ID cannot be taken to verify addresses', async () => {
  resetIdentityMock(true);
  renderAt(SignOnAdminPage, '/admin/sign-on');
  const form = await openNew('Add provider');
  await userEvent.click(form.getByRole('radio', { name: /SAML 2.0/ }));
  await userEvent.type(form.getByLabelText('Name'), 'Entra SAML');
  await userEvent.click(form.getByRole('button', { name: 'Save provider' }));
  const entra = within(await screen.findByRole('dialog', { name: /Entra SAML/ }));
  await userEvent.click(entra.getByRole('button', { name: 'Edit' }));
  await userEvent.type(
    entra.getByLabelText('Metadata URL'),
    'https://login.microsoftonline.com/0b6f5c1e-3f0a-4a63-9a43-2f3c6d1b7e55/federationmetadata/2007-06/federationmetadata.xml',
  );
  const verifies = entra.getByRole('checkbox', { name: /verifies e-mail addresses/ });
  expect(verifies).toBeDisabled();
  expect(verifies).not.toBeChecked();
  expect(entra.getByText(/Not for Microsoft Entra ID/)).toBeInTheDocument();
});

test('the devices page lists the linked provider accounts', async () => {
  resetIdentityMock(true);
  renderAt(DevicesPage, '/settings/devices');
  expect(await screen.findByText('No organization account linked')).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Link Example SSO' })).toBeInTheDocument();
});

test('a lost device’s passkey is removed after a confirmation; the last one stays', async () => {
  resetIdentityMock(true);
  renderAt(DevicesPage, '/settings/devices');
  await userEvent.click(await screen.findByRole('button', { name: 'Remove iPhone' }));
  const confirm = await screen.findByRole('dialog', { name: 'Remove the passkey “iPhone”?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Remove passkey' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Remove iPhone' })).not.toBeInTheDocument();
  });
  await userEvent.click(screen.getByRole('button', { name: 'Remove MacBook' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Remove passkey' }));
  expect(
    await screen.findByText(
      'This is the only way to sign in to the account, so the passkey stays.',
    ),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Remove MacBook' })).toBeInTheDocument();
});

test('an admin removes the passkey of a person’s lost device', async () => {
  resetIdentityMock(true);
  openPeople();
  const bob = await openRecord('Bob');
  expect(await bob.findByText('Passkeys of Bob')).toBeInTheDocument();
  await userEvent.click(bob.getByRole('button', { name: 'Remove iPhone' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Remove passkey' }));
  await waitFor(() => {
    expect(bob.queryByRole('button', { name: 'Remove iPhone' })).not.toBeInTheDocument();
  });
  expect(bob.getByRole('button', { name: 'Remove MacBook' })).toBeInTheDocument();
});

// The nth of the buttons, from the end for a negative n.
function nth(buttons: HTMLElement[], n: number): HTMLElement {
  const button = buttons.at(n);
  if (!button) throw new Error(`no button ${String(n)}`);
  return button;
}

test('SSO only needs an emergency account and turns on after a confirmation', async () => {
  resetIdentityMock(true);
  // Two members would lose their only way in.
  server.use(
    http.get('/sign-on/rules/effect', ({ response }) =>
      response(200).json({ sessions: 0, passkeys: 0, invitations: 0, unlinkedMembers: 2 }),
    ),
  );
  renderAt(SignOnAdminPage, '/admin/sign-on');
  await userEvent.click(nth(await screen.findAllByRole('button', { name: 'Edit' }), 0));
  await userEvent.click(screen.getByRole('checkbox', { name: /Single sign-on only/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save rules' }));
  const confirm = await screen.findByRole('dialog', { name: 'Turn on single sign-on only?' });
  expect(confirm).toHaveTextContent(
    'their passkeys are deleted, except the emergency accounts and guests',
  );
  expect(
    await within(confirm).findByText(/0 passkeys are deleted\. 0 pending invitations/),
  ).toBeInTheDocument();
  expect(confirm).toHaveTextContent(
    '2 members have a passkey and no sign-on link, so lose their only way in. Afterwards, send each a recovery invitation under People',
  );
  await userEvent.click(within(confirm).getByRole('button', { name: 'Turn on' }));
  expect(await screen.findByText(/needs an emergency account/)).toBeInTheDocument();

  await userEvent.click(nth(screen.getAllByRole('button', { name: 'Edit' }), -1));
  await userEvent.click(await screen.findByRole('checkbox', { name: /Ada Admin/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Save emergency accounts' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Save rules' }));
  await userEvent.click(await screen.findByRole('button', { name: 'Turn on' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Save rules' })).not.toBeInTheDocument();
  });
  expect(screen.getByText('Ada Admin')).toBeInTheDocument();
});

test('under SSO only the people page invites guests and sends members recovery invitations only', async () => {
  resetIdentityMock(true);
  mockSsoOnlyMode(true);
  openPeople();
  expect(await screen.findByRole('button', { name: 'Invite guest' })).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Invite people' })).not.toBeInTheDocument();
  const form = await openNew('Send recovery invitations');
  expect(form.queryByLabelText('Role')).not.toBeInTheDocument();
  // Bob's address is confirmed, Devika's is not, and Erin has no account.
  await userEvent.type(
    form.getByLabelText('Email addresses'),
    'bob@example.org\ndevika@example.org\nerin@example.org',
  );
  await userEvent.click(form.getByRole('button', { name: 'Send 3 recovery invitations' }));
  expect(await form.findAllByText('Invitation created')).toHaveLength(1);
  expect(
    form.getByText(
      'Goes by mail to this address. You do not see this link; Pending invitations shows whether the mail arrived.',
    ),
  ).toBeInTheDocument();
  expect(form.getByText(/Only the operator recovers this account/)).toBeInTheDocument();
  expect(
    form.getByText(/only guests are invited and members who have an account recovered/),
  ).toBeInTheDocument();
});

test('removing a provider says beforehand how many links go and who is left without a way in', async () => {
  resetIdentityMock(true);
  server.use(
    http.get('/sign-on/providers/{providerId}/removal', ({ response }) =>
      response(200).json({ links: 3, peopleWithoutWayIn: 2 }),
    ),
  );
  renderAt(SignOnAdminPage, '/admin/sign-on');
  const dialog = await openRecord('Example SSO');
  await userEvent.click(dialog.getByRole('button', { name: 'Remove Example SSO' }));
  const confirm = await screen.findByRole('dialog', { name: 'Remove Example SSO?' });
  expect(
    await within(confirm).findByText(/It has 3 links\. 2 people have no other way to sign in/),
  ).toBeInTheDocument();
  expect(confirm).toHaveTextContent('removed for good');
  await userEvent.click(within(confirm).getByRole('button', { name: 'Remove provider' }));
  await waitFor(() => {
    expect(screen.queryByText('Example SSO')).not.toBeInTheDocument();
  });
});

test('an admin sees an invitation whose mail was not delivered and sends it again', async () => {
  resetIdentityMock(true);
  resetInvitationMock();
  renderAt(
    () => (
      <>
        <SignedInTopics me={mockMe().id} />
        <PeopleAdminPage />
      </>
    ),
    '/admin/people',
  );
  const list = await screen.findByRole('region', { name: 'Pending invitations' });
  expect(await within(list).findByText('Mail not delivered')).toBeInTheDocument();
  const dialog = await openRecord('dora@example.org', list);
  await userEvent.click(dialog.getByRole('button', { name: 'Send the mail again' }));
  // The mock's mail server takes it at once and tells the list (invites.changed).
  expect(await within(list).findByText('Mail sent')).toBeInTheDocument();
});

test('signing in goes on to the page that was asked for, by a provider too', async () => {
  const starts: unknown[] = [];
  server.use(
    http.post('/sign-on/providers/{providerId}/start', async ({ request, response }) => {
      starts.push(await request.json());
      // Only a fragment: jsdom does not leave the document.
      return response(200).json({ url: `${window.location.href}#provider` });
    }),
  );
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  rememberAfterSignIn('/settings/devices');
  const root = createRootRoute();
  const router = createRouter({
    history: createMemoryHistory({ initialEntries: ['/sign-in'] }),
    routeTree: root.addChildren([
      createRoute({ getParentRoute: () => root, path: '/sign-in', component: SignInPage }),
      createRoute({
        getParentRoute: () => root,
        path: '/settings/devices',
        component: () => <p>devices</p>,
      }),
    ]),
  });
  render(
    <QueryClientProvider client={createQueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await userEvent.click(await screen.findByRole('button', { name: 'Sign in with Example SSO' }));
  await waitFor(() => {
    // Back to the sign-in page, which knows the page asked for.
    expect(starts).toEqual([{ redirectTo: '/sign-in' }]);
  });
  await userEvent.click(screen.getByRole('button', { name: 'Sign in with a passkey' }));
  expect(await screen.findByText('devices')).toBeInTheDocument();
  forgetAfterSignIn();
});

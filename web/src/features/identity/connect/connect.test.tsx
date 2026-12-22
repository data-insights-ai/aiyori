// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import i18next from 'i18next';
import { http, HttpResponse } from 'msw';

import { api } from '../../../api/client';
import { http as contract } from '../../../mocks/http';
import { signInAgain } from '../../../mocks/problem';
import { ConfirmItsYouDialog } from '../confirm/ConfirmItsYouDialog';
import { resetIdentityMock } from '../mocks/identity';
import { mockOAuthRequestId, resetOAuthMock } from '../mocks/oauth';
import { ConnectPage, ConnectStartPage } from './ConnectPage';
import { OwnerAccessNotices } from './OwnerAccessNotices';
import { leaveFor } from '../../../ui/navigation/leave';
import { renderRoutes } from '../../../test/routes';
import { server } from '../../../mocks/server';

beforeEach(() => {
  vi.mocked(leaveFor).mockClear();
  resetIdentityMock(true);
  resetOAuthMock();
});

// Renders the consent pages at path, as the signed-in frame mounts them.
function renderConnect(path: string) {
  return renderRoutes(path, { '/connect': ConnectStartPage, '/connect/$requestId': ConnectPage });
}

test('a person connects a tool as a new service account of their own, with less than it asked', async () => {
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const tool = await screen.findByRole('region', { name: 'The tool' });
  expect(within(tool).getByText('Desk Assistant')).toBeInTheDocument();
  expect(within(tool).getByText('desk.example.org')).toBeInTheDocument();
  expect(within(tool).getByText('Not confirmed')).toBeInTheDocument();
  expect(within(tool).getByText(/^Aiyori cannot confirm which app this is/)).toBeInTheDocument();
  expect(
    await screen.findByText('Never granted this way: People and accounts as an admin: Read.'),
  ).toBeInTheDocument();
  expect(screen.getByText(/^A new account reads no channel yet/)).toBeInTheDocument();
  expect(screen.queryByLabelText('Only these channels')).not.toBeInTheDocument();
  const chat = await screen.findByRole('group', { name: 'Channels and messages' });
  expect(within(chat).getByRole('radio', { name: 'Read and change' })).toBeChecked();
  expect(screen.queryByText(/chat:/)).not.toBeInTheDocument();
  await userEvent.click(within(chat).getByRole('radio', { name: 'Read' }));
  await userEvent.click(screen.getByRole('checkbox', { name: /My message to the tool is my yes/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Connect' }));
  await waitFor(() => {
    expect(leaveFor).toHaveBeenCalledWith(expect.stringContaining('code=mockcode'));
  });
  const { data: agents } = await api.GET('/agents', { params: { query: {} } });
  const account = agents?.items.find((a) => a.displayName === 'Desk Assistant');
  expect(account?.runtime).toBe('external');
  const { data: keys } = await api.GET('/agents/{agentId}/api-keys', {
    params: { path: { agentId: account?.id ?? '' } },
  });
  expect(keys?.items[0]).toMatchObject({
    scopes: ['chat:read'],
    client: { provenHost: 'desk.example.org' },
  });
});

const authorize = (params: Record<string, string>) =>
  '/connect?' +
  new URLSearchParams({
    response_type: 'code',
    client_id: 'desk',
    redirect_uri: 'https://desk.example.org/back',
    code_challenge: 'challenge',
    code_challenge_method: 'S256',
    state: 'st',
    ...params,
  }).toString();

/** Opens a new request of the desk client, as its tool would. */
async function openRequest() {
  const { data } = await api.POST('/oauth-requests', {
    body: { query: authorize({}).slice('/connect?'.length) },
  });
  if (!data?.request) throw new Error('no request');
  return data.request;
}

test('asking for more widens the grant there is, which keeps its limits and the message as the yes', async () => {
  await api.POST('/oauth-requests/{requestId}/approval', {
    params: { path: { requestId: mockOAuthRequestId } },
    body: { scopes: ['chat:read'], newAgent: 'Desk', messageIsYes: true },
  });
  renderConnect(`/connect/${(await openRequest()).id}`);
  expect(await screen.findByText('Already granted: Read.')).toBeInTheDocument();
  expect(
    await screen.findByText("The tool's grant on this account keeps its channels and end date."),
  ).toBeInTheDocument();
  expect(screen.queryByLabelText('Valid until')).not.toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: /My message to the tool is my yes/ })).toBeChecked();
  await userEvent.click(screen.getByRole('button', { name: 'Connect' }));
  await waitFor(() => {
    expect(leaveFor).toHaveBeenCalledWith(expect.stringContaining('code=mockcode'));
  });
  expect((await openRequest()).granted).toEqual([
    expect.objectContaining({ scopes: ['chat:read', 'chat:write'], messageIsYes: true }),
  ]);
});

test('what is granted already is marked only for the account the tool would act as', async () => {
  await api.POST('/oauth-requests/{requestId}/approval', {
    params: { path: { requestId: mockOAuthRequestId } },
    body: { scopes: ['chat:read'], newAgent: 'Desk' },
  });
  await api.POST('/agents', { body: { runtime: 'external', displayName: 'Notes', owner: 'me' } });
  renderConnect(`/connect/${(await openRequest()).id}`);
  expect(await screen.findByText('Already granted: Read.')).toBeInTheDocument();
  const account = screen.getByRole('combobox', { name: /^Agent/ });
  await userEvent.selectOptions(account, 'Create a new one');
  expect(screen.queryByText(/^Already granted/)).not.toBeInTheDocument();
  await userEvent.selectOptions(account, 'Notes');
  expect(screen.queryByText(/^Already granted/)).not.toBeInTheDocument();
  await userEvent.selectOptions(account, 'Desk');
  expect(screen.getByText('Already granted: Read.')).toBeInTheDocument();
});

test('the account the tool acts as shows where it runs and its owner’s envelope opt-in', async () => {
  await api.POST('/agents', { body: { runtime: 'external', displayName: 'Notes', owner: 'me' } });
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const account = await screen.findByRole('combobox', { name: /^Agent/ });
  expect(screen.queryByText(/^Reached only/)).not.toBeInTheDocument();
  await within(account).findByRole('option', { name: 'Notes' });
  await userEvent.selectOptions(account, 'Notes');
  expect(await screen.findByText('Reached only where it is a member.')).toBeInTheDocument();
  const askers = within(
    await screen.findByRole('group', { name: 'Who may ask it where it is no member' }),
  );
  const onlyMe = askers.getByRole('radio', { name: /Only me/ });
  await waitFor(() => {
    expect(onlyMe).toBeEnabled();
  });
  expect(askers.getByRole('radio', { name: /Nobody/ })).toBeChecked();
  await userEvent.click(onlyMe);
  await waitFor(() => {
    expect(onlyMe).toBeChecked();
  });
});

test("the scopes read in the reader's language, not as ids or the contract's English", async () => {
  await i18next.changeLanguage('de');
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const chat = await screen.findByRole('group', { name: 'Kanäle und Nachrichten' });
  expect(within(chat).getByRole('radio', { name: 'Lesen und ändern' })).toBeChecked();
  expect(
    await screen.findByText(
      'Auf diesem Weg nie gewährt: Personen und Konten als Administrator: Lesen.',
    ),
  ).toBeInTheDocument();
});

test("an unconfirmed tool with a metadata document names the address it returns to, not the document's host", async () => {
  const { data } = await api.GET('/oauth-requests/{requestId}', {
    params: { path: { requestId: mockOAuthRequestId } },
  });
  server.use(
    http.get('/api/v1/oauth-requests/:requestId', () =>
      HttpResponse.json({
        ...data,
        client: { ...data?.client, provenHost: 'tools.example.com', source: 'metadata' },
        redirectUri: 'http://127.0.0.1:53682/callback',
      }),
    ),
  );
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const tool = await screen.findByRole('region', { name: 'The tool' });
  expect(within(tool).getByText('127.0.0.1:53682')).toBeInTheDocument();
  expect(within(tool).queryByText('tools.example.com')).not.toBeInTheDocument();
});

/** Answers the mock request with scopes as asked, and keeps the scopes
 * each approval sends. */
async function askFor(scopes: string[]) {
  const { data } = await api.GET('/oauth-requests/{requestId}', {
    params: { path: { requestId: mockOAuthRequestId } },
  });
  const sent: string[][] = [];
  server.use(
    http.get('/api/v1/oauth-requests/:requestId', () => HttpResponse.json({ ...data, scopes })),
    http.post('/api/v1/oauth-requests/:requestId/approval', async ({ request }) => {
      sent.push(((await request.json()) as { scopes: string[] }).scopes);
      return HttpResponse.json({ redirectTo: 'https://desk.example.org/back?code=c' });
    }),
  );
  return sent;
}

test('a scope the page does not know is shown by its id, and goes out only ticked', async () => {
  const sent = await askFor(['chat:read', 'future:read']);
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const unknown = await screen.findByRole('checkbox', { name: 'future:read' });
  expect(unknown).toBeChecked();
  await userEvent.click(unknown);
  await userEvent.click(screen.getByRole('button', { name: 'Connect' }));
  await waitFor(() => {
    expect(sent).toEqual([['chat:read']]);
  });
});

test('nothing can be connected while the scopes load, nor when they fail', async () => {
  const sent = await askFor(['chat:read', 'chat:write']);
  let fail: (() => void) | undefined;
  server.use(
    http.get(
      '/api/v1/api-key-scopes',
      () =>
        new Promise<Response>((resolve) => {
          fail = () => {
            resolve(
              HttpResponse.json(
                { type: 'about:blank', title: 'Unavailable', status: 503 },
                { status: 503 },
              ),
            );
          };
        }),
    ),
  );
  renderConnect(`/connect/${mockOAuthRequestId}`);
  const connect = await screen.findByRole('button', { name: 'Connect' });
  expect(connect).toBeDisabled();
  expect(screen.queryByRole('radio')).not.toBeInTheDocument();
  await waitFor(() => {
    expect(fail).toBeDefined();
  });
  fail?.();
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(connect).toBeDisabled();
  expect(sent).toEqual([]);
});

test('refusing sends the browser back with nothing connected', async () => {
  renderConnect(`/connect/${mockOAuthRequestId}`);
  await userEvent.click(await screen.findByRole('button', { name: 'Refuse' }));
  await waitFor(() => {
    expect(leaveFor).toHaveBeenCalledWith(expect.stringContaining('error=access_denied'));
  });
});

test('a request that is gone says so', async () => {
  renderConnect('/connect/0193a5d0-0000-7000-a300-0000000000ff');
  expect(await screen.findByText('This request is no longer open')).toBeInTheDocument();
});

test('the authorization endpoint opens the consent page of the request it started', async () => {
  window.history.replaceState(null, '', authorize({}));
  const router = renderConnect(authorize({}));
  expect(await screen.findByRole('region', { name: 'The tool' })).toBeInTheDocument();
  expect(router.state.location.pathname).toMatch(/^\/connect\/[0-9a-f-]{36}$/);
});

test('a client the server could not trust is named as such, and the browser stays', async () => {
  window.history.replaceState(null, '', authorize({ redirect_uri: 'https://evil.example/back' }));
  renderConnect(authorize({ redirect_uri: 'https://evil.example/back' }));
  expect(
    await screen.findByText('This tool asked to return to an address it did not register'),
  ).toBeInTheDocument();
  expect(leaveFor).not.toHaveBeenCalled();
});

test('an error the client may see sends the browser back to it', async () => {
  window.history.replaceState(null, '', authorize({ code_challenge_method: 'plain' }));
  renderConnect(authorize({ code_challenge_method: 'plain' }));
  await waitFor(() => {
    expect(leaveFor).toHaveBeenCalledWith(expect.stringContaining('error=invalid_request'));
  });
});

// A request of Desk Assistant waiting for the person; n tells ids apart.
function waiting(n: string) {
  return {
    id: `0193a5d0-0000-7000-a300-0000000000${n}1`,
    keyId: `0193a5d0-0000-7000-a300-0000000000${n}2`,
    agentId: `0193a5d0-0000-7000-a300-0000000000${n}3`,
    client: {
      id: 'desk',
      name: 'Desk Assistant',
      provenHost: 'desk.example.org',
      confirmed: true,
      source: 'metadata' as const,
    },
    scopes: ['chat:read'],
    reason: 'to summarize what you missed',
    state: 'waiting' as const,
    createdAt: '2026-11-27T09:00:00Z',
  };
}

test('the owner lets a connected tool read for one request', async () => {
  resetOAuthMock([waiting('a')]);
  renderRoutes('/', { '/': OwnerAccessNotices });
  const notice = await screen.findByRole('region', {
    name: 'Desk Assistant (desk.example.org) asks to read for you',
  });
  expect(
    within(notice).getByText('The tool says: “to summarize what you missed”'),
  ).toBeInTheDocument();
  expect(await within(notice).findByText(/Channels and messages: Read/)).toBeInTheDocument();
  await userEvent.click(within(notice).getByRole('button', { name: 'For this request' }));
  await waitFor(() => {
    expect(screen.queryByRole('region', { name: /asks to read for you/ })).not.toBeInTheDocument();
  });
});

test('a standing yes from a stale session asks to confirm it is you first', async () => {
  resetOAuthMock([waiting('b')]);
  server.use(
    contract.post('/owner-access-requests/{requestId}/decision', ({ response }) =>
      response('default').json(
        signInAgain('a standing yes needs a sign-in within the last 10 minutes'),
        { status: 403 },
      ),
    ),
  );
  renderRoutes('/', {
    '/': () => (
      <>
        <OwnerAccessNotices />
        <ConfirmItsYouDialog />
      </>
    ),
  });
  const notice = await screen.findByRole('region', { name: /asks to read for you/ });
  const standing = within(notice).getByRole('button', { name: 'Until the connection ends' });
  await userEvent.click(standing);
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
  await waitFor(() => {
    expect(standing).toBeEnabled();
  });
  // Cancelling leaves the request waiting, without an error.
  expect(within(notice).queryByRole('alert')).not.toBeInTheDocument();
});

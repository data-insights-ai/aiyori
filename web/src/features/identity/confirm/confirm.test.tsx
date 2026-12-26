// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { act, render, renderHook, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import type { ReactNode } from 'react';

import { Declined, problemType } from '../../../api/problem';
import { createQueryClient } from '../../../app/queryClient';
import { http } from '../../../mocks/http';
import { problem, signInAgain } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { resetIdentityMock } from '../mocks/identity';
import { useInvites } from '../queries';
import { ceremonies } from '../webauthn';
import { ConfirmItsYouDialog } from './ConfirmItsYouDialog';
import { answerConfirm, confirmItsYou, freshly } from './confirming';

const passkey = { getPasskey: vi.fn() };
Object.assign(ceremonies, passkey);

// A sign-on never answers (it leaves the page): end each question.
afterEach(() => {
  answerConfirm(false);
});

function withDialog() {
  resetIdentityMock(true);
  const client = createQueryClient();
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
  render(<ConfirmItsYouDialog />, { wrapper });
  return wrapper;
}

/** Answers the question with a passkey once it is asked. */
async function confirmByPasskey() {
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(await within(ask).findByRole('button', { name: 'Use passkey' }));
}

test('a single sign-on account confirms at its own provider, freshly, back to this page', async () => {
  withDialog();
  const ours = '0193a5d0-0000-7000-8000-0000000000b2';
  const starts: { providerId: string; body: unknown }[] = [];
  server.use(
    http.get('/me/passkeys', ({ response }) => response(200).json({ items: [] })),
    // Two providers of one name: only the link's id tells them apart.
    http.get('/sign-on', ({ response }) =>
      response(200).json({
        providers: [
          { id: '0193a5d0-0000-7000-8000-0000000000b1', name: 'Corp' },
          { id: ours, name: 'Corp' },
        ],
        ssoOnly: false,
      }),
    ),
    http.get('/me/sign-on-links', ({ response }) =>
      response(200).json({
        items: [
          {
            id: '0193a5d0-0000-7000-8000-0000000000c1',
            issuer: 'https://login.example.org',
            providerId: ours,
            providerName: 'Corp',
            createdAt: '2026-11-27T09:00:00Z',
          },
        ],
      }),
    ),
    http.post('/sign-on/providers/{providerId}/start', async ({ params, request, response }) => {
      starts.push({ providerId: params.providerId, body: await request.json() });
      // Only a fragment: jsdom does not leave the document.
      return response(200).json({ url: `${window.location.href}#provider` });
    }),
  );
  window.history.replaceState({}, '', '/settings/api-keys?tab=mine');
  act(() => {
    void confirmItsYou();
  });
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(await within(ask).findByRole('button', { name: 'Continue with Corp' }));
  await waitFor(() => {
    expect(starts).toEqual([
      { providerId: ours, body: { fresh: true, redirectTo: '/settings/api-keys?tab=mine' } },
    ]);
  });
  window.history.replaceState({}, '', '/');
});

test('invitations refused for a stale session are sent again after confirming, the rest kept', async () => {
  const wrapper = withDialog();
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  const sent: string[][] = [];
  const invite = (email: string, role: 'admin' | 'member') => ({
    email,
    invite: {
      id: crypto.randomUUID(),
      email,
      role,
      expiresAt: '2026-12-12T09:00:00Z',
      mailed: true,
    },
  });
  server.use(
    http.post('/invites', async ({ request, response }) => {
      const { items } = await request.json();
      sent.push(items.map((row) => row.email));
      const stale = sent.length === 1;
      return response(200).json({
        items: items.map((row) =>
          row.role === 'admin' && stale
            ? { email: row.email, problem: signInAgain('needs a recent sign-in') }
            : invite(row.email, row.role === 'admin' ? 'admin' : 'member'),
        ),
      });
    }),
  );
  // Read after each render: the mutation's state as the page sees it.
  let invites: ReturnType<typeof useInvites> | undefined;
  function Probe() {
    invites = useInvites();
    return null;
  }
  render(<Probe />, { wrapper });
  act(() => {
    invites?.mutate([
      { email: 'mia@example.org', role: 'member' },
      { email: 'ada@example.org', role: 'admin' },
      { email: 'lea@example.org', role: 'member' },
    ]);
  });
  await confirmByPasskey();
  await waitFor(() => {
    expect(invites?.isSuccess).toBe(true);
  });
  expect(sent).toEqual([
    ['mia@example.org', 'ada@example.org', 'lea@example.org'],
    ['ada@example.org'],
  ]);
  expect(invites?.data?.map((row) => [row.email, row.invite?.role])).toEqual([
    ['mia@example.org', 'member'],
    ['ada@example.org', 'admin'],
    ['lea@example.org', 'member'],
  ]);
});

test('the links of the first answer stay when sending the refused invitations again fails', async () => {
  const wrapper = withDialog();
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  let sent = 0;
  server.use(
    http.post('/invites', ({ response }) => {
      sent += 1;
      if (sent > 1)
        return response('default').json(
          { type: 'about:blank', title: 'Internal error', status: 500 },
          { status: 500 },
        );
      return response(200).json({
        items: [
          {
            email: 'mia@example.org',
            invite: {
              id: crypto.randomUUID(),
              email: 'mia@example.org',
              role: 'member',
              expiresAt: '2026-12-12T09:00:00Z',
              mailed: false,
              link: 'https://chat.example/join#once',
            },
          },
          { email: 'ada@example.org', problem: signInAgain('needs a recent sign-in') },
        ],
      });
    }),
  );
  const { result } = renderHook(() => useInvites(), { wrapper });
  act(() => {
    result.current.mutate([
      { email: 'mia@example.org', role: 'member' },
      { email: 'ada@example.org', role: 'admin' },
    ]);
  });
  await confirmByPasskey();
  await waitFor(() => {
    expect(result.current.isPending).toBe(false);
  });
  expect(sent).toBe(2);
  expect(result.current.data?.map((row) => row.invite?.link ?? row.problem?.status)).toEqual([
    'https://chat.example/join#once',
    403,
  ]);
});

test('changes asking while the question is open share it: cancel declines both, unsent', async () => {
  withDialog();
  const stale = { error: { type: problemType('sign-in-again') } };
  const sendA = vi.fn().mockResolvedValue(stale);
  const sendB = vi.fn().mockResolvedValue(stale);
  let a: Promise<unknown> | undefined;
  let b: Promise<unknown> | undefined;
  act(() => {
    // What each change ends with: its answer, or what it threw.
    a = freshly(sendA).catch((error: unknown) => error);
    b = freshly(sendB).catch((error: unknown) => error);
  });
  const ask = await screen.findByRole('dialog', { name: "Confirm it's you" });
  await userEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
  expect(await a).toBeInstanceOf(Declined);
  expect(await b).toBeInstanceOf(Declined);
  expect([sendA.mock.calls.length, sendB.mock.calls.length]).toEqual([1, 1]);
  // The next change asks again.
  act(() => {
    void freshly(sendA).catch(() => undefined);
  });
  expect(await screen.findByRole('dialog', { name: "Confirm it's you" })).toBeInTheDocument();
});

test('ways that could not be read are an error with Try again, not "no way"', async () => {
  withDialog();
  passkey.getPasskey.mockResolvedValue({ id: 'credential' });
  server.use(
    http.get('/me/passkeys', ({ response }) =>
      response('default').json(problem(500), { status: 500 }),
    ),
  );
  act(() => {
    void confirmItsYou();
  });
  expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong');
  expect(screen.queryByText(/ask an admin/i)).toBeNull();
  server.resetHandlers();
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }));
  expect(await screen.findByRole('button', { name: 'Use passkey' })).toBeInTheDocument();
});

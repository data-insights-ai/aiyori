// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Invitations of the mock server, which sends mail: a new address's link
// by mail when asked (a guest's is shown), a mailed recovery per existing
// account.
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mockAllAccounts, mockMe } from './identity';
import { mockIsSsoOnly } from './signOn';

type InviteResult = components['schemas']['InviteResult'];
type Role = components['schemas']['Role'];

/** One row of a bulk invitation, as on the server: a new address gets its
 * link, or with mail it goes by mail, an existing account's recovery goes
 * by mail to it with no link,
 * only the operator recovers an admin or a compliance account or one whose
 * address is unconfirmed, under "SSO
 * only" a new address is 409 but a guest's, and what is no address is 422. */
function inviteResult(row: { email: string; role: Role; mail?: boolean }, i: number): InviteResult {
  const email = row.email.trim().toLowerCase();
  if (!/^[^@\s]+@[^@\s]+$/.test(email))
    return {
      email: row.email,
      problem: { ...problem(422), detail: 'email: not an e-mail address' },
    };
  const account = mockAllAccounts().find((u) => u.email === email);
  if (
    account &&
    (account.role === 'admin' || account.role === 'compliance' || account.emailConfirmed === false)
  )
    return {
      email: row.email,
      problem: {
        ...problem(422),
        detail: 'email: only the operator recovers this account (aiyori invite)',
        reason: 'operatorRecovers',
      },
    };
  if (!account && mockIsSsoOnly() && row.role !== 'guest')
    return {
      email: row.email,
      problem: {
        ...problem(409),
        detail: 'role: while ssoOnly is on, only guests are invited and members recovered',
        reason: 'ssoOnly',
      },
    };
  const invite = {
    id: `0193a5d0-0000-7000-8000-0000000c${String(i).padStart(4, '0')}`,
    email,
    role: row.role,
    expiresAt: '2026-11-28T09:00:00Z',
  };
  if (account || (row.mail && row.role !== 'guest'))
    return { email: row.email, invite: { ...invite, mailed: true } };
  return {
    email: row.email,
    invite: {
      ...invite,
      mailed: false,
      link: `${window.location.origin}/join#${row.role === 'guest' ? 'mock-guest-invite' : 'mock-invite'}`,
    },
  };
}

type Invite = components['schemas']['Invite'];

/** The pending invitations: one whose mail was not delivered, so the
 * list shows what an admin does about it, and those the mock issued. */
const pending: { list: Invite[] } = { list: [] };

/** Starts the list with the undelivered invitation alone; tests call it. */
export function resetInvitationMock() {
  pending.list = [
    {
      id: '0193a5d0-0000-7000-8000-0000000c9999',
      email: 'dora@example.org',
      role: 'member',
      expiresAt: '2026-11-28T09:00:00Z',
      mailed: true,
      mailState: 'failed',
    },
  ];
}
resetInvitationMock();

/** Tells the signed-in admin's lists that the invitations changed. */
function changed() {
  const me = mockMe();
  mockRealtime.emit(`user:${me.id}`, { type: 'invites.changed', userId: me.id });
}

export const invitationHandlers = [
  http.get('/invites', ({ response }) => response(200).json({ items: pending.list })),
  http.post('/invites', async ({ request, response }) => {
    const body = await request.json();
    const items = body.items.map((row, i) => inviteResult(row, i));
    for (const item of items) {
      if (!item.invite) continue;
      const issued = item.invite;
      pending.list = [
        {
          id: issued.id,
          email: issued.email,
          role: issued.role,
          expiresAt: issued.expiresAt,
          mailed: issued.mailed,
          ...(issued.mailed ? { mailState: 'sent' as const } : {}),
        },
        ...pending.list.filter((i) => i.email !== issued.email),
      ];
    }
    changed();
    return response(200).json({ items });
  }),
  // The mock's mail server takes every mail at once.
  http.post('/invites/{inviteId}/mail', ({ params, response }) => {
    const invite = pending.list.find((i) => i.id === params.inviteId);
    if (!invite) return response('default').json(problem(404), { status: 404 });
    if (!invite.mailed) return response('default').json(problem(409), { status: 409 });
    invite.mailState = 'sent';
    changed();
    return response(200).json({ ...invite, mailState: 'sending' });
  }),
];

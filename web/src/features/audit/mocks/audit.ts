// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { mockAccounts } from '../../identity/mocks/identity';
import { generatedName, seededLarge } from '../../../mocks/scale';

type AuditEvent = components['schemas']['AuditEvent'];
type AuditAction = components['schemas']['AuditAction'];

// What an entry names besides its number and action.
interface Entry {
  actor?: string | undefined;
  target: string;
  details?: Record<string, string>;
  outcome?: AuditEvent['outcome'];
}

// Entries recorded while the mock runs, newest first, above the seed.
const recorded: AuditEvent[] = [];

/** Someone does something the log records: the entry and the realtime
 * event the server sends each admin (audit.recorded), here the caller. */
export function mockAuditEntry(actor: string, action: AuditAction, target: string) {
  recorded.unshift({
    id: crypto.randomUUID(),
    at: new Date().toISOString(),
    actor,
    action,
    target,
    outcome: 'success',
    details: {},
  });
  mockRealtime.emit(`user:${mockAccounts()[0]?.id ?? ''}`, { type: 'audit.recorded' });
}

export function resetRecorded() {
  recorded.length = 0;
}

// A fixed audit log, newest first, for `pnpm dev:mock` and the tests.
function seed(): AuditEvent[] {
  const [ada, bob] = mockAccounts();
  const entry = (
    n: number,
    action: AuditAction,
    { actor, target, details = {}, outcome = 'success' }: Entry,
  ): AuditEvent => ({
    id: `0193a5d0-0000-7000-9000-${String(n).padStart(12, '0')}`,
    at: `2026-11-27T09:${String(n).padStart(2, '0')}:00Z`,
    ...(actor ? { actor } : {}),
    action,
    target,
    outcome,
    ip: '203.0.113.7',
    requestId: `req-${String(n)}`,
    details,
  });
  return [
    ...(seededLarge ? large(ada?.id ?? '') : []),
    // An entry of a feature that is gone (team mailboxes): the log keeps it.
    entry(7, 'mailbox.connected', {
      actor: ada?.id,
      target: 'mailboxes/m1',
      details: { address: 'support@example.org' },
    }),
    entry(6, 'channel.member_added', {
      actor: ada?.id,
      target: `channels/c1/members/${bob?.id ?? ''}`,
      details: { role: 'member' },
    }),
    entry(5, 'api_key.created', {
      actor: ada?.id,
      target: 'api-keys/k1',
      details: { scopes: 'chat:read', channels: 'c1' },
    }),
    entry(4, 'session.sign_in_failed', { target: 'sessions', outcome: 'failure' }),
    entry(3, 'session.signed_in', { actor: bob?.id, target: 'sessions/s2' }),
    entry(2, 'invite.created', {
      actor: ada?.id,
      target: 'invites/i1',
      details: { role: 'member' },
    }),
    entry(1, 'session.signed_in', { actor: ada?.id, target: 'sessions/s1' }),
  ];
}

/** The large seed (scale.ts): 300 sign-ins and channel changes on the day
 * before, newest first. */
function large(actor: string): AuditEvent[] {
  const actions: AuditAction[] = ['session.signed_in', 'channel.member_added', 'api_key.created'];
  return Array.from({ length: 300 }, (_, i) => {
    const n = 300 - i;
    const at = new Date(Date.UTC(2026, 10, 26, 0, 0, 0) + n * 4 * 60_000).toISOString();
    return {
      id: `0193a5d0-0000-7000-9000-1${String(n).padStart(11, '0')}`,
      at,
      actor,
      action: actions[n % actions.length] ?? 'session.signed_in',
      target: `channels/${generatedName(n)}`,
      outcome: n % 17 === 0 ? 'failure' : 'success',
      ip: '203.0.113.7',
      requestId: `req-large-${String(n)}`,
      details: {},
    };
  });
}

function matching(url: string): AuditEvent[] {
  const q = new URL(url).searchParams;
  const actor = q.get('actor');
  const action = q.get('action');
  const since = q.get('since');
  const until = q.get('until');
  return [...recorded, ...seed()].filter(
    (e) =>
      (!actor || e.actor === actor) &&
      (!action || e.action === action) &&
      (!since || e.at >= since) &&
      (!until || e.at <= until),
  );
}

function csv(events: AuditEvent[]): string {
  const cell = (v: string) => `"${v.replaceAll('"', '""')}"`;
  const rows = events.map((e) =>
    [
      e.id,
      e.at,
      e.actor ?? '',
      e.keyId ?? '',
      e.action,
      e.target,
      e.outcome,
      e.ip ?? '',
      e.requestId ?? '',
      JSON.stringify(e.details),
    ]
      .map(cell)
      .join(','),
  );
  return (
    ['id,at,actor,keyId,action,target,outcome,ip,requestId,details', ...rows].join('\n') + '\n'
  );
}

export const auditHandlers = [
  http.get('/audit-events', ({ request, response }) =>
    response(200).json({ items: matching(request.url), retentionDays: 365 }),
  ),
  http.get('/audit-events/export', ({ request, response }) => {
    const events = matching(request.url);
    const asCSV = new URL(request.url).searchParams.get('format') === 'csv';
    return response.untyped(
      new Response(asCSV ? csv(events) : JSON.stringify(events), {
        headers: {
          'Content-Type': asCSV ? 'text/csv; charset=utf-8' : 'application/json',
          'Content-Disposition': `attachment; filename="audit.${asCSV ? 'csv' : 'json'}"`,
        },
      }),
    );
  }),
];

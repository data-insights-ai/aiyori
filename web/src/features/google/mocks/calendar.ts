// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { accountWith } from './accounts';

// A person's calendar as the server reads it at Google: busy every
// weekday from 10 to 11 and from 14 to 15 (UTC), a review in the first
// hour. The details answer only once the person let them be read.

const hour = 60 * 60 * 1000;

/** The events created so far, numbering the next one. */
let created = 0;

/** The busy hours between from and to. */
function busyBetween(from: Date, to: Date) {
  const out: { start: string; end: string }[] = [];
  const day = new Date(Date.UTC(from.getUTCFullYear(), from.getUTCMonth(), from.getUTCDate()));
  for (let d = day.getTime(); d < to.getTime(); d += 24 * hour) {
    const weekday = new Date(d).getUTCDay();
    if (weekday === 0 || weekday === 6) continue;
    for (const h of [10, 14]) {
      const start = d + h * hour;
      if (start + hour > from.getTime() && start < to.getTime())
        out.push({
          start: new Date(start).toISOString(),
          end: new Date(start + hour).toISOString(),
        });
    }
  }
  return out;
}

/** The range asked for, or why it is refused. */
function range(url: string): { from: Date; to: Date } | undefined {
  const q = new URL(url).searchParams;
  const from = new Date(q.get('from') ?? '');
  const to = new Date(q.get('to') ?? '');
  const ok = to.getTime() > from.getTime() && to.getTime() - from.getTime() <= 31 * 24 * hour;
  return ok ? { from, to } : undefined;
}

/** The calendar's answer for a range: 409 while the connection does not
 * hold it, 422 for a range that is refused. */
function answer<T>(access: string, url: string, body: (from: Date, to: Date) => T) {
  const account = accountWith(access, url);
  if (account === undefined) return { status: 409 as const };
  const r = range(url);
  return r
    ? { status: 200 as const, body: { account, ...body(r.from, r.to) } }
    : { status: 422 as const };
}

export const calendarHandlers = [
  http.get('/calendar/free-busy', ({ request, response }) => {
    const a = answer('calendar', request.url, (from, to) => ({
      timeZone: 'Europe/Vienna',
      calendars: [{ id: 'me', name: 'Calendar', primary: true, busy: busyBetween(from, to) }],
    }));
    return a.status === 200
      ? response(200).json(a.body)
      : response('default').json(problem(a.status), { status: a.status });
  }),
  http.get('/calendar/events', ({ request, response }) => {
    const a = answer('calendarDetails', request.url, (from, to) => ({
      timeZone: 'Europe/Vienna',
      items: busyBetween(from, to).map((b, i) => ({
        id: `mock-busy-${b.start.replace(/\D/g, '')}`,
        calendarId: 'me',
        title: i % 2 === 0 ? 'Review' : 'Customer call',
        start: b.start,
        end: b.end,
        allDay: false,
        free: false,
        attendees: ['Bob'],
        attendeeAddresses: ['bob@example.org'],
      })),
    }));
    if (a.status === 409 || a.status === 422)
      return response('default').json(problem(a.status), { status: a.status });
    return response(200).json(a.body);
  }),
  http.post('/calendar/events', async ({ request, response }) => {
    const body = await request.json();
    const account = accountWith('calendarWrite', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), { status: 409 });
    if (!body.title || !body.start || !body.end)
      return response('default').json(problem(422), { status: 422 });
    const event = {
      id: `mock-event-${String(++created)}`,
      link: 'https://calendar.google.com/calendar/event?eid=mock',
      calendarId: 'me',
      title: body.title,
      start: body.start,
      end: body.end,
      allDay: body.allDay ?? false,
      free: false,
      attendees: body.attendees ?? [],
    };
    return response(201).json({ account, event });
  }),
  http.patch('/calendar/events/{eventId}', async ({ params, request, response }) => {
    const body = await request.json();
    const account = accountWith('calendarWrite', request.url, body.account);
    if (account === undefined) return response('default').json(problem(409), { status: 409 });
    const start = body.start ?? new Date().toISOString();
    return response(200).json({
      account,
      event: {
        id: params.eventId,
        calendarId: 'me',
        title: body.title ?? 'Review',
        start,
        end: body.end ?? new Date(new Date(start).getTime() + hour).toISOString(),
        allDay: body.allDay ?? false,
        free: false,
        attendees: body.attendees ?? [],
      },
    });
  }),
  http.delete('/calendar/events/{eventId}', ({ request, response }) => {
    if (accountWith('calendarWrite', request.url) === undefined)
      return response('default').json(problem(409), { status: 409 });
    return response(204).empty();
  }),
];

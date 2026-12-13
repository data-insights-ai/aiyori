// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// Wall-clock time in a named time zone. The app reads and picks every
// time in the person's zone (people's useTimeZone), not the device's: a
// laptop on a trip keeps showing the times its owner lives by until they
// switch. These are the one place that converts.

/** Date format options in `timeZone`; undefined is the device's zone. */
export function zoned(timeZone: string | undefined): { timeZone?: string } {
  return timeZone ? { timeZone } : {};
}

/** A wall-clock reading: month 1 to 12, weekday 0 (Sunday) to 6. */
export interface WallClock {
  year: number;
  month: number;
  day: number;
  hour: number;
  minute: number;
  weekday: number;
}

const weekdays = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];

// One format per zone: making one is costly, and a page renders many
// times (the day separators, the "when" menus' presets) on each change.
const clocks = new Map<string, Intl.DateTimeFormat>();

function clockIn(zone: string): Intl.DateTimeFormat {
  let clock = clocks.get(zone);
  if (!clock) {
    clock = new Intl.DateTimeFormat('en-US', {
      timeZone: zone,
      hourCycle: 'h23',
      year: 'numeric',
      month: 'numeric',
      day: 'numeric',
      hour: 'numeric',
      minute: 'numeric',
      weekday: 'short',
    });
    clocks.set(zone, clock);
  }
  return clock;
}

/** What a clock in `zone` shows at `at`. */
export function wallClock(at: Date, zone: string): WallClock {
  const parts = clockIn(zone).formatToParts(at);
  const part = (type: Intl.DateTimeFormatPartTypes) =>
    parts.find((p) => p.type === type)?.value ?? '';
  return {
    year: Number(part('year')),
    month: Number(part('month')),
    day: Number(part('day')),
    hour: Number(part('hour')),
    minute: Number(part('minute')),
    weekday: weekdays.indexOf(part('weekday')),
  };
}

/** How far `zone` is ahead of UTC at `at`, in milliseconds. */
function offset(at: Date, zone: string): number {
  const w = wallClock(at, zone);
  const asUtc = Date.UTC(w.year, w.month - 1, w.day, w.hour, w.minute);
  return asUtc - Math.floor(at.getTime() / 60_000) * 60_000;
}

/** The instant a clock in `zone` shows this day and time. A day or hour
 * past its end rolls over (day 32 is the next month's first). Twice, as the
 * offset at the guess may differ from the one at the answer (a change to
 * or from daylight saving time between them). */
export function atWallClock(
  w: Pick<WallClock, 'year' | 'month' | 'day' | 'hour' | 'minute'>,
  zone: string,
): Date {
  const local = Date.UTC(w.year, w.month - 1, w.day, w.hour, w.minute);
  const first = local - offset(new Date(local), zone);
  return new Date(local - offset(new Date(first), zone));
}

/** Whether two instants fall on the same day in `zone`. */
export function sameDay(a: Date, b: Date, zone: string): boolean {
  const x = wallClock(a, zone);
  const y = wallClock(b, zone);
  return x.year === y.year && x.month === y.month && x.day === y.day;
}

const pad = (n: number) => String(n).padStart(2, '0');

/** The day an instant falls on in `zone`, as a date field holds it:
 * "2026-11-27". */
export function dayIn(at: Date, zone: string): string {
  const w = wallClock(at, zone);
  return `${String(w.year)}-${pad(w.month)}-${pad(w.day)}`;
}

/** The day `n` days after `day` (YYYY-MM-DD), before it for a negative n. */
export function addDays(day: string, n: number): string {
  const [y = 0, m = 1, d = 1] = day.split('-').map(Number);
  const at = new Date(Date.UTC(y, m - 1, d + n));
  return `${String(at.getUTCFullYear())}-${pad(at.getUTCMonth() + 1)}-${pad(at.getUTCDate())}`;
}

/** The instant a clock in `zone` shows `hour`:`minute` on `day`
 * (YYYY-MM-DD); undefined for no day. */
export function atDayTime(
  day: string,
  hour: number,
  minute: number,
  zone: string,
): Date | undefined {
  const d = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (!d) return undefined;
  return atWallClock(
    { year: Number(d[1]), month: Number(d[2]), day: Number(d[3]), hour, minute },
    zone,
  );
}

/** The last second of `day` (YYYY-MM-DD) in `zone`: an end that keeps the
 * whole day. */
export function endOfDay(day: string, zone: string): Date | undefined {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(day)) return undefined;
  const next = atDayTime(addDays(day, 1), 0, 0, zone);
  return next && new Date(next.getTime() - 1000);
}

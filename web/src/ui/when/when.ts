// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { atDayTime, atWallClock, dayIn, wallClock } from './zone';

// Times are picked in the person's time zone (`zone`, people's
// useTimeZone) and go to the API as instants (ISO 8601 in UTC).

/** A choice in a "when" menu: its text key and the time it stands for. */
export type Preset = { key: string; at: Date };

const minutes = (now: Date, n: number) => new Date(now.getTime() + n * 60_000);

/** `ahead` days after today at 9:00 in `zone`. */
function dayAt9(now: Date, zone: string, ahead: number): Date {
  const w = wallClock(now, zone);
  return atWallClock({ ...w, day: w.day + ahead, hour: 9, minute: 0 }, zone);
}

/** The next day at 9:00. */
function tomorrowAt9(now: Date, zone: string): Date {
  return dayAt9(now, zone, 1);
}

/** The next Monday at 9:00, a week ahead when today is Monday. */
function mondayAt9(now: Date, zone: string): Date {
  return dayAt9(now, zone, (8 - wallClock(now, zone).weekday) % 7 || 7);
}

/** When "Send later" offers to send. */
export function sendPresets(now: Date, zone: string): Preset[] {
  return [
    { key: 'in30Minutes', at: minutes(now, 30) },
    { key: 'tomorrow', at: tomorrowAt9(now, zone) },
    { key: 'monday', at: mondayAt9(now, zone) },
  ];
}

/** When "Remind" and "Snooze" offer to remind, as Mattermost does. */
export function remindPresets(now: Date, zone: string): Preset[] {
  return [
    { key: 'in30Minutes', at: minutes(now, 30) },
    { key: 'in1Hour', at: minutes(now, 60) },
    { key: 'in2Hours', at: minutes(now, 120) },
    { key: 'tomorrow', at: tomorrowAt9(now, zone) },
  ];
}

const pad = (n: number) => String(n).padStart(2, '0');

/** A day and time of day in `zone` as the date and time fields hold them. */
export function toFields(at: Date, zone: string): { day: string; time: string } {
  const w = wallClock(at, zone);
  return { day: dayIn(at, zone), time: `${pad(w.hour)}:${pad(w.minute)}` };
}

/** The instant of a day (YYYY-MM-DD) and time (HH:MM) in `zone`;
 * undefined while either is incomplete. */
export function fromFields(day: string, time: string, zone: string): Date | undefined {
  const t = /^(\d{2}):(\d{2})$/.exec(time);
  return t ? atDayTime(day, Number(t[1]), Number(t[2]), zone) : undefined;
}

/** How a time reads in a list, in `zone` and the reader's clock (useClock):
 * "Fri, 27 Nov, 09:00". */
export function formatWhen(
  at: string | Date,
  language: string,
  zone: string,
  clock: Pick<Intl.DateTimeFormatOptions, 'hourCycle'>,
): string {
  return new Intl.DateTimeFormat(language, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
    timeZone: zone,
    ...clock,
  }).format(new Date(at));
}

/** The longest `/remind` arguments read: a reminder's text is at most
 * 1,000 characters. */
const remindInputLimit = 1000;

/**
 * Reads the arguments of `/remind`: `me <what> at 15:30`, `… in 20 min`,
 * `… in 2 hours` or `… tomorrow`: the text and when, in `zone`, or
 * undefined when they name no time. "at" a time already past today means
 * tomorrow. A longer input than a reminder's text may be is no command:
 * the expressions below backtrack, and a message of 40,000 characters
 * would make them slow.
 */
export function parseRemind(
  args: string,
  now: Date,
  zone: string,
): { text: string; at: Date } | undefined {
  if (args.length > remindInputLimit) return undefined;
  const rest = /^me\s+(.+)$/is.exec(args.trim())?.[1];
  if (rest === undefined) return undefined;
  const found = atTime(rest, now, zone) ?? inDuration(rest, now) ?? tomorrowOf(rest, now, zone);
  if (!found) return undefined;
  const text = found.text.replace(/^to\s+/i, '').trim();
  return text === '' ? undefined : { text, at: found.at };
}

type Found = { text: string; at: Date } | undefined;

function atTime(rest: string, now: Date, zone: string): Found {
  const m = /^(.+?)\s+at\s+(\d{1,2})(?::(\d{2}))?$/i.exec(rest);
  if (!m?.[1] || !m[2]) return undefined;
  const [hour, minute] = [Number(m[2]), Number(m[3] ?? 0)];
  if (hour > 23 || minute > 59) return undefined;
  const w = wallClock(now, zone);
  const today = atWallClock({ ...w, hour, minute }, zone);
  const at = today > now ? today : atWallClock({ ...w, day: w.day + 1, hour, minute }, zone);
  return { text: m[1], at };
}

function inDuration(rest: string, now: Date): Found {
  const m = /^(.+?)\s+in\s+(\d+)\s*(m|min|mins|minutes?|h|hours?)$/i.exec(rest);
  if (!m?.[1] || !m[2] || !m[3]) return undefined;
  const n = Number(m[2]) * (m[3].toLowerCase().startsWith('h') ? 60 : 1);
  return n > 0 ? { text: m[1], at: minutes(now, n) } : undefined;
}

function tomorrowOf(rest: string, now: Date, zone: string): Found {
  const m = /^(.+?)\s+tomorrow$/i.exec(rest);
  return m?.[1] ? { text: m[1], at: tomorrowAt9(now, zone) } : undefined;
}

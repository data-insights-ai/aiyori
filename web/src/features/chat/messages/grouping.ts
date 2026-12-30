// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { wallClock, zoned } from '../../../ui/when';
import type { Message } from '..';

/** Messages of one author within this time read as one group. */
const groupWindow = 5 * 60_000;

/** A row of the message list: a day's separator or a message, which
 * continues its author's group when it follows their last one closely. */
export type Row =
  | { kind: 'day'; key: string; day: Date }
  | { kind: 'message'; key: string; message: Message; continued: boolean };

/** Rows for messages oldest first: a separator before each new day (in
 * timeZone, the reader's), and consecutive messages of one author
 * grouped (a shared channel's other side posts as one account, so its
 * authors' names group too; a webhook groups under one name and emoji).
 * A deleted message ends a group, and a system message is in none. */
export function rowsOf(messages: Message[], timeZone: string): Row[] {
  const rows: Row[] = [];
  let previous: Message | undefined;
  for (const m of messages) {
    const at = new Date(m.createdAt);
    const before = previous ? new Date(previous.createdAt) : undefined;
    const newDay = before === undefined || dayKey(before, timeZone) !== dayKey(at, timeZone);
    if (newDay) rows.push({ kind: 'day', key: `day-${dayKey(at, timeZone)}`, day: at });
    const gap = before === undefined ? Infinity : at.getTime() - before.getTime();
    const continued =
      previous !== undefined && sameSender(previous, m) && !newDay && gap < groupWindow;
    rows.push({ kind: 'message', key: m.id, message: m, continued });
    previous = m;
  }
  return rows;
}

/** Whether two messages show the same name beside their author: the other
 * side's author, the webhook's name and emoji, the author's workflow. */
function sameByline(a: Message, b: Message): boolean {
  return (
    a.origin?.authorName === b.origin?.authorName &&
    a.persona?.name === b.persona?.name &&
    a.persona?.emoji === b.persona?.emoji &&
    a.automation?.workflowName === b.automation?.workflowName
  );
}

/** Whether m continues previous's group: the same author under the same
 * name, the other side's author or webhook name and emoji, the same
 * workflow of theirs or none, after a
 * message that is neither deleted nor a system line, and none itself; one
 * that shows a command stands alone. */
function sameSender(previous: Message, m: Message): boolean {
  return (
    previous.authorId === m.authorId &&
    sameByline(previous, m) &&
    !previous.deleted &&
    !previous.system &&
    !m.system &&
    !previous.command &&
    !m.command
  );
}

/** The calendar day of d in timeZone, as YYYY-MM-DD. */
function dayKey(d: Date, timeZone: string): string {
  const w = wallClock(d, timeZone);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${String(w.year)}-${pad(w.month)}-${pad(w.day)}`;
}

/** How a date is written: the reader's language and time zone. */
export interface Locale {
  language: string;
  timeZone: string;
}

/** "Today", "Yesterday" or the date, in the reader's language. */
export function dayLabel(
  day: Date,
  now: Date,
  { language, timeZone }: Locale,
  words: { today: string; yesterday: string },
): string {
  const yesterday = new Date(now.getTime() - 24 * 60 * 60_000);
  if (dayKey(day, timeZone) === dayKey(now, timeZone)) return words.today;
  if (dayKey(day, timeZone) === dayKey(yesterday, timeZone)) return words.yesterday;
  const sameYear = dayKey(day, timeZone).slice(0, 4) === dayKey(now, timeZone).slice(0, 4);
  return day.toLocaleDateString(language, {
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    ...(sameYear ? {} : { year: 'numeric' }),
    ...zoned(timeZone),
  });
}

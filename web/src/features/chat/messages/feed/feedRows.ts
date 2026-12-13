// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { rowsOf } from '../grouping';
import type { Message } from '../..';

/** A message of the feed, with the day it starts when it is that day's
 * first: in the feed every row is one article, so a day's heading travels
 * with its first message. */
export interface FeedRow {
  key: string;
  message: Message;
  continued: boolean;
  day?: Date;
  /** A divider under the message: a thread's count of replies. */
  after?: string;
}

/** The feed's rows for messages oldest first, its days in timeZone (the
 * reader's). */
export function feedRowsOf(messages: Message[], timeZone: string): FeedRow[] {
  const out: FeedRow[] = [];
  let day: Date | undefined;
  for (const row of rowsOf(messages, timeZone)) {
    if (row.kind === 'day') {
      day = row.day;
      continue;
    }
    out.push({ key: row.key, message: row.message, continued: row.continued, ...(day && { day }) });
    day = undefined;
  }
  return out;
}

/** The indexes to render: the visible ones, and those that must stay in
 * the DOM wherever the reader scrolls (the focused article, so focus is
 * not lost when it scrolls out of view, and the one being edited). */
export function withPinned(visible: number[], pinned: readonly number[]): number[] {
  // The focused and the edited row are often the same: list it once.
  const extra = [...new Set(pinned)].filter((i) => i >= 0 && !visible.includes(i));
  return extra.length === 0 ? visible : [...visible, ...extra].sort((a, b) => a - b);
}

/** The index of the article a key moves focus to, or undefined for a key
 * the feed leaves alone (WAI-ARIA feed pattern, with arrows as well). */
export function nextIndex(key: string, from: number, count: number): number | undefined {
  const moves: Record<string, number> = {
    ArrowDown: from + 1,
    PageDown: from + 1,
    ArrowUp: from - 1,
    PageUp: from - 1,
    Home: 0,
    End: count - 1,
  };
  const to = moves[key];
  if (to === undefined) return undefined;
  return Math.min(Math.max(to, 0), count - 1);
}

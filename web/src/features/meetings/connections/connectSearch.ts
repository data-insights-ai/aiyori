// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { callTools, type MeetingTool } from '../meetingQueries';

/** What /meetings/connect is opened with: the tool, and the call to
 * create once connected (the server's /meet answer links here). */
export interface ConnectSearch {
  tool?: MeetingTool;
  channel?: string;
  title?: string;
  thread?: string;
}

/** Reads /meetings/connect's search: only a call tool, and texts. Its own
 * module, so the router reads it without loading the page. */
export function connectSearch(search: Record<string, unknown>): ConnectSearch {
  const out: ConnectSearch = {};
  const tool = callTools.find((t) => t === search.tool);
  if (tool) out.tool = tool;
  for (const key of ['channel', 'title', 'thread'] as const) {
    const v = search[key];
    if (typeof v === 'string' && v !== '') out[key] = v;
  }
  return out;
}

/** /meetings/connect with its search, where Google sends the browser back
 * once the person connected. */
export function connectPath(search: ConnectSearch): string {
  const q = new URLSearchParams(
    Object.entries(search).filter((e): e is [string, string] => typeof e[1] === 'string'),
  );
  return `/meetings/connect?${q.toString()}`;
}

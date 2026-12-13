// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The search of the channel route: the open thread, and the message to
 * jump to (search and the inbox link to it). Its own module, so the router
 * reads it without loading the chat pages. */
export function channelSearch(search: Record<string, unknown>): {
  thread?: string;
  message?: string;
} {
  return {
    ...(typeof search.thread === 'string' ? { thread: search.thread } : {}),
    ...(typeof search.message === 'string' ? { message: search.message } : {}),
  };
}

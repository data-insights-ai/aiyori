// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainCached, plainOnly } from '../chat';

import { useLaterPages, refreshLater, scheduleKeys } from '../scheduledmessages';

export type Draft = components['schemas']['Draft'];

/** The person's drafts, the last edited first, a page at a time. */
export function useDraftPages() {
  return useLaterPages([...scheduleKeys.drafts, 'pages'], async (page) => {
    const { data, error, response } = await api.GET('/drafts', {
      params: { query: { ...page } },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** The query of a place's draft (useDraftAt). */
export const draftKey = (channelId: string, threadRootId: string | undefined) =>
  [...scheduleKeys.drafts, 'at', channelId, threadRootId ?? ''] as const;

/** The person's draft for a channel, or for a thread in it, with its full
 * text (the list has snippets only); empty when there is none. */
export async function readDraft(
  channelId: string,
  threadRootId: string | undefined,
  signal: AbortSignal,
) {
  const { data, error, response } = await api.GET('/drafts', {
    params: { query: { channelId, ...(threadRootId === undefined ? {} : { threadRootId }) } },
    signal,
  });
  if (error) fail(error, response);
  return data.items[0]?.markdown ?? '';
}

export type DraftRequest = components['schemas']['DraftRequest'];

// Browsers refuse keepalive bodies above 64 KiB in all, so a draft
// keeps some room below that.
const keepaliveLimit = 60 * 1024;

/** Whether a draft is small enough to be sent with keepalive as the page
 * goes away. Its 40,000 characters can be up to 160 KB of UTF-8. */
export function fitsKeepalive(body: DraftRequest) {
  return new TextEncoder().encode(JSON.stringify(body)).length <= keepaliveLimit;
}

/** Saves a draft as the page goes away: keepalive lets the request
 * outlive the page, which a mutation would not; with no time to ask the
 * marks, only into a channel the cache holds as plain. */
export function saveDraftOnExit(client: QueryClient, body: DraftRequest) {
  if (!plainCached(client, body.channelId)) return;
  void api.PUT('/drafts', { body, keepalive: true }).catch(() => undefined);
}

/** Saves a draft; an empty text removes it. The server reads it: only of a
 * channel known to be plain. It fails once `account` (accountSignal) ended. */
export async function saveDraft(client: QueryClient, body: DraftRequest, account: AbortSignal) {
  await plainOnly(client, body.channelId);
  account.throwIfAborted();
  const { error, response } = await api.PUT('/drafts', { body, signal: account });
  account.throwIfAborted();
  if (error) fail(error, response);
  void refreshLater(client, scheduleKeys.drafts);
}

export function useDeleteDraft() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (draftId: string) => {
      const { error, response } = await api.DELETE('/drafts/{draftId}', {
        params: { path: { draftId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => refreshLater(queryClient, scheduleKeys.drafts),
  });
}

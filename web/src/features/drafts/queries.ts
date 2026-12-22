// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainCached, plainOnly } from '../chat';

import { useLaterPages, refreshLater, scheduleKeys } from '../scheduledmessages';
import { quietChange } from '../../ui/failedChanges';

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

/** The person's draft for a channel, or for a thread in it, with its full
 * text (the list has snippets only). */
export function useDraftAt(channelId: string, threadRootId: string | undefined) {
  const draft = useQuery({
    queryKey: [...scheduleKeys.drafts, 'at', channelId, threadRootId ?? ''],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/drafts', {
        params: { query: { channelId, ...(threadRootId === undefined ? {} : { threadRootId }) } },
      });
      if (error) fail(error, response);
      return data.items[0] ?? null;
    },
  });
  return { loaded: draft.isSuccess, draft: draft.data ?? undefined };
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

export function useSaveDraft() {
  const queryClient = useQueryClient();
  return useMutation({
    meta: quietChange,
    mutationFn: async (body: DraftRequest) => {
      // The server reads a draft: only of a channel known to be plain.
      await plainOnly(queryClient, body.channelId);
      const { error, response } = await api.PUT('/drafts', { body });
      if (error) fail(error, response);
    },
    onSuccess: () => refreshLater(queryClient, scheduleKeys.drafts),
  });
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

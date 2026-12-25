// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { plainOnly } from '../chat';
import { schemaNumber } from './schemaNumber';

export type Document = components['schemas']['Document'];
export type DocumentWithText = components['schemas']['DocumentWithText'];
export type DocumentCommit = components['schemas']['DocumentCommit'];
export type NewDocumentCommit = components['schemas']['NewDocumentCommit'];
export type DocumentPolicy = components['schemas']['DocumentPolicy'];
export type DocumentPolicyChange = components['schemas']['DocumentPolicyChange'];

/** Whether the server lists a document as one of an encrypted
 * conversation, whose title and text it does not know. */
export const isSealed = (d: Document) => d.sealed !== undefined;

// document.changed on the channel's topic makes these stale (realtime.ts);
// the open editor hears the event itself and fetches the commits.
export const documentKeys = {
  all: ['documents'] as const,
  /** All but the texts, which an open editor keeps up to date itself. */
  allButTexts: (
    ['list', 'ofChannel', 'comments', 'gone', 'edits', 'versions', 'policy', 'liveBlocks'] as const
  ).map((of) => ['documents', of] as const),
  list: (channelId: string) => ['documents', 'list', channelId] as const,
  ofChannel: (channelId: string) => ['documents', 'ofChannel', channelId] as const,
  text: (documentId: string) => ['documents', 'text', documentId] as const,
  comments: (channelId: string) => ['documents', 'comments', channelId] as const,
  commentsOn: (d: { id: string; channelId: string }) =>
    ['documents', 'comments', d.channelId, d.id] as const,
  sealedComments: (channelId: string) => ['documents', 'comments', channelId, 'sealed'] as const,
  /** That what this device keeps of a conversation is still there. */
  gone: (channelId: string) => ['documents', 'gone', channelId] as const,
  edits: (documentId: string) => ['documents', 'edits', documentId] as const,
  versions: (documentId: string) => ['documents', 'versions', documentId] as const,
  version: (documentId: string, version: number) =>
    ['documents', 'versions', documentId, version] as const,
  policy: ['documents', 'policy'] as const,
  liveBlocks: ['documents', 'liveBlocks'] as const,
};

/** A conversation's documents, the newest first, a page at a time: the
 * list, and the cards of the messages, which share it. */
export function useDocuments(channelId: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: documentKeys.list(channelId),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/channels/{channelId}/documents', {
        params: {
          path: { channelId },
          query: { limit: 200, ...(pageParam && { cursor: pageParam }) },
        },
      });
      if (error) fail(error, response);
      // One of another conversation is not shown by this one's rules.
      return { ...data, items: data.items.filter((d) => d.channelId === channelId) };
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

const refreshed = (client: QueryClient, channelId: string) =>
  client.invalidateQueries({ queryKey: documentKeys.list(channelId) });

export function useCreateDocument(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (title: string) => {
      // An encrypted conversation's title is not the server's to read.
      await plainOnly(client, channelId);
      const { data, error, response } = await api.POST('/channels/{channelId}/documents', {
        params: { path: { channelId } },
        body: { title },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refreshed(client, channelId),
  });
}

export function useRenameDocument(document: { id: string; channelId: string }) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (title: string) => {
      await plainOnly(client, document.channelId);
      const { data, error, response } = await api.PATCH('/channel-documents/{documentId}', {
        params: { path: { documentId: document.id } },
        body: { title },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refreshed(client, document.channelId),
  });
}

export function useDeleteDocument(
  document: { id: string; channelId: string },
  onDeleted?: () => void,
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/channel-documents/{documentId}', {
        params: { path: { documentId: document.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => {
      onDeleted?.();
      return refreshed(client, document.channelId);
    },
  });
}

/** The workspace's policy for documents with the operator's ceilings. */
export function useDocumentPolicy() {
  return useQuery({
    queryKey: documentKeys.policy,
    // No event tells of a change; what the policy refuses, the server does.
    staleTime: 60_000,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/document-policy');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the policy from the version read; a 409 means another admin
 * changed it meanwhile. */
export function useSetDocumentPolicy() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: DocumentPolicyChange) => {
      const { data, error, response } = await api.PUT('/document-policy', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      client.setQueryData(documentKeys.policy, data);
    },
  });
}

/** A document with its text. The page reads it once, where the editor
 * starts; from there the commits bring what changes. */
export function useDocumentText(documentId: string) {
  return useQuery({
    queryKey: documentKeys.text(documentId),
    staleTime: Number.POSITIVE_INFINITY,
    gcTime: 0,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channel-documents/{documentId}', {
        params: { path: { documentId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

const at = (documentId: string) => ({ path: { documentId } });

/** The calls of the open editor (together/session.ts), which are no
 * queries: each leads to the next. */
export const documentCalls = {
  send: async (documentId: string, commit: Omit<NewDocumentCommit, 'schema'>) => {
    const { data, error, response } = await api.POST('/channel-documents/{documentId}/commits', {
      params: at(documentId),
      body: { ...commit, schema: schemaNumber },
    });
    if (error) fail(error, response);
    return data;
  },
  after: async (documentId: string, version: number) => {
    const { data, error, response } = await api.GET('/channel-documents/{documentId}/commits', {
      params: { ...at(documentId), query: { after: version, limit: 200 } },
    });
    if (error) fail(error, response);
    return data.items;
  },
  caret: (documentId: string, place: components['schemas']['DocumentCaret']) => {
    // One that did not get through is not worth telling anyone.
    api
      .POST('/channel-documents/{documentId}/caret', { params: at(documentId), body: place })
      .catch(() => undefined);
  },
};

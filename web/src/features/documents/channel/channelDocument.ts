// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { Channel } from '../../chat';
import { type Document, documentKeys } from '../queries';

/** Whether a conversation has a channel document: a channel the server
 * reads, no direct conversation. */
export const hasChannelDocument = (channel: Channel) =>
  channel.kind !== 'direct' && !channel.encrypted;

/** The document a channel shows first; null until someone opened it. */
export const channelDocumentQuery = (channelId: string) =>
  queryOptions({
    queryKey: documentKeys.ofChannel(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/document', {
        params: { path: { channelId } },
      });
      if (response.status === 404) return null;
      if (error) fail(error, response);
      return data;
    },
  });

export const useChannelDocument = (channelId: string, enabled: boolean) =>
  useQuery({ ...channelDocumentQuery(channelId), enabled });

/** Opens a channel's document, creating it on first use. */
export function useOpenChannelDocument(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/channels/{channelId}/document', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (document) => {
      client.setQueryData(documentKeys.ofChannel(channelId), document);
    },
  });
}

/** Makes a document its channel's. */
export function useSetChannelDocument(document: Document) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.PUT('/channels/{channelId}/document', {
        params: { path: { channelId: document.channelId } },
        body: { documentId: document.id },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (set) => {
      client.setQueryData(documentKeys.ofChannel(document.channelId), set);
      return client.invalidateQueries({ queryKey: documentKeys.list(document.channelId) });
    },
  });
}

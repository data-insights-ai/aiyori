// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import type { CustomEmojiSource } from '../slots';

export type CustomEmoji = components['schemas']['CustomEmoji'];

// Under chat's keys, so a resync after a reconnect refetches them;
// emoji.changed (realtime.ts) makes them stale.
export const emojiKey = ['chat', 'emoji'] as const;

/** The largest custom emoji the server takes (emoji.MaxSize, internal/modules/emoji). */
export const maxEmojiBytes = 256 * 1024;

/** How many custom emoji one request reads. */
const emojiPage = 500;

/** Where its image is; `still` is the first frame of an animated one. The
 * id in the URL lets the browser keep it for a day: a name deleted and
 * added again has a new id. */
export function emojiImageUrl(e: CustomEmoji, still = false): string {
  const v = `v=${encodeURIComponent(e.id)}`;
  return `/api/v1/emoji/${e.name}/image?${still ? 'still=true&' : ''}${v}`;
}

/** The workspace's custom emoji and whether the caller may add one, read
 * page by page; emoji.changed refetches them. */
export function useCustomEmoji() {
  return useQuery({
    queryKey: emojiKey,
    queryFn: async () => {
      const items: CustomEmoji[] = [];
      let cursor: string | undefined;
      for (;;) {
        const { data, error, response } = await api.GET('/emoji', {
          params: { query: { limit: emojiPage, ...(cursor ? { cursor } : {}) } },
        });
        if (error) fail(error, response);
        items.push(...data.items);
        if (!data.nextCursor) return { items, canAdd: data.canAdd };
        cursor = data.nextCursor;
      }
    },
  });
}

/** The custom emoji as chat shows them in messages, reactions and the
 * picker (slot customEmoji); undefined while they load. */
export const workspaceEmoji: CustomEmojiSource['emoji'] = function useWorkspaceEmoji() {
  return useCustomEmoji().data?.items;
};

export function useAddCustomEmoji() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ name, file }: { name: string; file: File }) => {
      const { data, error, response } = await api.PUT('/emoji/{name}', {
        params: { path: { name } },
        body: file as unknown as string,
        bodySerializer: (body) => body,
        headers: { 'Content-Type': 'application/octet-stream' },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: emojiKey }),
  });
}

export function useDeleteCustomEmoji() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      const { error, response } = await api.DELETE('/emoji/{name}', { params: { path: { name } } });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: emojiKey }),
  });
}

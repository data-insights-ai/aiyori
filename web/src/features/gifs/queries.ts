// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { integrationKeys } from '../integrations';

// Under the integrations' keys, so a resync after a reconnect refetches
// them with those. gifs.changed (realtime.ts) makes the settings stale.
export const gifKeys = {
  settings: [...integrationKeys.all, 'gif-settings'] as const,
  search: (q: string) => [...integrationKeys.all, 'gifs', q] as const,
};

export type GifSettings = components['schemas']['GifSettings'];
export type GifSettingsChange = components['schemas']['GifSettingsChange'];
export type Gif = components['schemas']['Gif'];

/** Whether GIF search is on; while it is off nothing of it shows. */
export function useGifSettings() {
  return useQuery({
    queryKey: gifKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/gif-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useUpdateGifSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: GifSettingsChange) => {
      const { data, error, response } = await api.PATCH('/gif-settings', { body });
      if (error) fail(error, response);
      return data;
    },
    // The composer's menu offers /gif only while GIF search is on.
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: gifKeys.settings }),
        queryClient.invalidateQueries({ queryKey: integrationKeys.allCommands }),
      ]),
  });
}

/** The GIFs the server found for a search, once one is typed; the server
 * asks the provider, the browser never does. */
export function useGifSearch(q: string) {
  return useQuery({
    queryKey: gifKeys.search(q),
    enabled: q !== '',
    queryFn: async () => {
      const { data, error, response } = await api.GET('/gifs', { params: { query: { q } } });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Where the server passes a GIF on from the provider; `still` is its
 * first frame. */
export function gifImageUrl(id: string, still = false): string {
  return `/api/v1/gifs/${id}/image${still ? '?still=true' : ''}`;
}

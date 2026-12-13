// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type Hold = components['schemas']['Hold'];
export type HoldInput = components['schemas']['HoldInput'];
export type HoldExport = components['schemas']['HoldExport'];
export type HoldChannel = components['schemas']['HoldChannel'];
export type HoldStep = components['schemas']['HoldStep'];

/** The holds' queries, named for realtime events (the feature's realtime.ts). */
export const holdsKeys = {
  all: ['holds'] as const,
  list: ['holds', 'list'] as const,
  exports: (holdId: string) => ['holds', 'exports', holdId] as const,
  settings: ['holds', 'settings'] as const,
  /** A hold's steps, or the settings' for none. */
  steps: (holdId?: string) => ['holds', 'steps', holdId ?? 'settings'] as const,
  key: ['holds', 'key'] as const,
  channels: (q: string) => ['holds', 'channels', q] as const,
};

/** The holds, newest first, a page at a time; for compliance accounts. */
export function useHolds() {
  return useInfiniteQuery({
    queryKey: holdsKeys.list,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/holds', {
        params: { query: { limit: 50, ...(pageParam ? { cursor: pageParam } : {}) } },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** A mutation of the holds that refetches them all: a change shows in the
 * list, the open hold and its exports alike. */
function useHoldsMutation<A>(fn: (args: A) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: holdsKeys.all }),
  });
}

export function useCreateHold() {
  return useHoldsMutation(async (body: HoldInput) => {
    const { data, error, response } = await api.POST('/holds', { body });
    if (error) fail(error, response);
    return data;
  });
}

export function useUpdateHold(hold: Hold) {
  return useHoldsMutation(async (body: HoldInput) => {
    const { data, error, response } = await api.PUT('/holds/{holdId}', {
      params: { path: { holdId: hold.id } },
      body: { ...body, version: hold.version },
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useReleaseHold(holdId: string) {
  return useHoldsMutation(async (reason: string) => {
    const { data, error, response } = await api.POST('/holds/{holdId}/release', {
      params: { path: { holdId } },
      body: { reason },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** A hold's exports, newest first. */
export function useHoldExports(holdId: string) {
  return useQuery({
    queryKey: holdsKeys.exports(holdId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/holds/{holdId}/exports', {
        params: { path: { holdId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useRequestExport(holdId: string) {
  return useHoldsMutation(async (reason: string) => {
    const { data, error, response } = await api.POST('/holds/{holdId}/exports', {
      params: { path: { holdId } },
      body: { reason },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** Downloads an export, which the server hands out once, as a file. */
export function useDownloadExport(holdId: string, exportId: string) {
  return useHoldsMutation(async (reason: string) => {
    const { data, error, response } = await api.POST(
      '/holds/{holdId}/exports/{exportId}/download',
      {
        params: { path: { holdId, exportId } },
        body: { reason },
        parseAs: 'blob',
      },
    );
    if (error) fail(error, response);
    const url = URL.createObjectURL(data);
    const link = document.createElement('a');
    link.href = url;
    link.download = `legal-hold-${exportId}.zip`;
    link.click();
    // The download starts after this task; revoking at once can cancel it.
    setTimeout(() => {
      URL.revokeObjectURL(url);
    }, 0);
  });
}

/** The key that verifies the exports' manifests. */
export function useExportKey() {
  return useQuery({
    queryKey: holdsKeys.key,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/hold-export-key');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useHoldSettings() {
  return useQuery({
    queryKey: holdsKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/hold-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useSetHoldSettings() {
  return useHoldsMutation(async (body: components['schemas']['HoldSettingsInput']) => {
    const { data, error, response } = await api.PUT('/hold-settings', { body });
    if (error) fail(error, response);
    return data;
  });
}

/** The public and private channels whose names hold q, which a hold may
 * name whether or not the compliance account is a member. */
export function useHoldChannelSearch(q: string) {
  return useQuery({
    queryKey: holdsKeys.channels(q),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/hold-channels', {
        params: { query: { q } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The steps of a hold, or of the settings without one, with their
 * reasons, newest first. */
export function useHoldSteps(holdId?: string) {
  return useQuery({
    queryKey: holdsKeys.steps(holdId),
    queryFn: async () => {
      const { data, error, response } = holdId
        ? await api.GET('/holds/{holdId}/steps', { params: { path: { holdId } } })
        : await api.GET('/hold-settings/steps');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

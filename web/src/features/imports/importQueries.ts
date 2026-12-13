// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, rawBody, searchPage } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

/** The imports' queries; import.updated (realtime.ts) makes them stale. */
export const importKeys = {
  all: ['imports'] as const,
};

export type Import = components['schemas']['Import'];

/** The newest imports from Mattermost; admins only. */
export function useImports() {
  return useQuery({
    queryKey: importKeys.all,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/imports', {
        params: { query: { limit: 20 } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: importKeys.all });
}

/** Uploads a bulk export; the server reads it in the background. */
export function useUploadImport() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (file: File) => {
      const { data, error, response } = await api.POST('/imports', {
        ...rawBody(file),
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Starts an import of a team with the bots confirmed, after storing where
 * the people the admin changed go (mapImportPeople), or goes on with one
 * that was interrupted. */
export function useStartImport() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ id, team, bots, people = [] }: StartImport) => {
      if (people.length > 0) {
        const mapped = await api.PUT('/imports/{importId}/people', {
          params: { path: { importId: id } },
          body: { items: people },
        });
        if (mapped.error) fail(mapped.error, mapped.response);
      }
      const { data, error, response } = await api.POST('/imports/{importId}/start', {
        params: { path: { importId: id } },
        body: { team, bots },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Deletes an import that is not running, with its archive. */
export function useDeleteImport() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE('/imports/{importId}', {
        params: { path: { importId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Whether an admin starts the import now: it is read, or it stopped and
 * goes on. */
export function startable(run: Import): boolean {
  return (
    run.state === 'ready' ||
    (run.state === 'failed' && run.failure === 'interrupted' && run.team !== undefined)
  );
}

export type ImportPerson = components['schemas']['ImportPerson'];
export type ImportPersonMapping = components['schemas']['ImportPersonMapping'];

/** What starting an import takes: the team, its bots and the people the
 * admin sent elsewhere than suggested. */
interface StartImport {
  id: string;
  team: string;
  bots: string[];
  people?: ImportPersonMapping[];
}

/** The people of a read export's team by username, a page at a time,
 * each with where the import takes them (listImportPeople). */
export function useImportPeople(id: string, team: string) {
  return useInfiniteQuery({
    queryKey: [...importKeys.all, id, 'people', team],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/imports/{importId}/people', {
        params: {
          path: { importId: id },
          query: { team, limit: 100, ...searchPage('', pageParam) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

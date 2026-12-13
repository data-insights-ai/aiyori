// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { keepPreviousData, useQuery } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { googleKeys } from '../googleQueries';

export type DriveFile = components['schemas']['DriveFile'];

const driveKeys = {
  // Under the connections, so connecting or disconnecting refreshes it.
  connection: [...googleKeys.reads, 'drive'] as const,
  search: (q: string) => [...googleKeys.reads, 'drive', 'search', q] as const,
  file: (id: string) => [...googleKeys.reads, 'drive', 'file', id] as const,
};

/** Whether one of the caller's Google accounts reads Drive. */
export function useDriveConnection() {
  return useQuery({
    queryKey: driveKeys.connection,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/drive');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Whether the caller reads Drive at all. */
export function useHasDrive(): boolean {
  const d = useDriveConnection().data;
  return d?.connected === true;
}

/** The files the caller can open whose name or text holds q. */
export function useDriveSearch(q: string, enabled: boolean) {
  return useQuery({
    queryKey: driveKeys.search(q),
    enabled,
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/drive/files', {
        params: { query: q === '' ? {} : { q } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A file's card as the reader sees it; null when they cannot open it
 * or read no Drive, so the link stays plain. */
export function useDriveFile(id: string) {
  return useQuery({
    queryKey: driveKeys.file(id),
    staleTime: 5 * 60 * 1000,
    retry: false,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/drive/files/{fileId}', {
        params: { path: { fileId: id } },
      });
      if ([403, 404, 409].includes(response.status)) return null;
      if (error) fail(error, response);
      return data;
    },
  });
}

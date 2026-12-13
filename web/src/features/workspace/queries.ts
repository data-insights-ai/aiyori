// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api, rawBody } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type Workspace = components['schemas']['Workspace'];
export type WorkspaceSettings = components['schemas']['WorkspaceSettings'];
export type WorkspaceChange = components['schemas']['WorkspaceSettingsChange'];

export const workspaceKeys = {
  all: ['workspace'] as const,
  public: ['workspace', 'public'] as const,
  settings: ['workspace', 'settings'] as const,
  statistics: ['workspace', 'statistics'] as const,
  hosts: ['workspace', 'hosts'] as const,
  switches: ['workspace', 'switches'] as const,
};

/** The workspace's name, logo, language and time zone; public, so the
 * sign-in page shows them too. */
export function useWorkspace() {
  return useQuery({
    queryKey: workspaceKeys.public,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workspace');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Every setting and the server's bounds, for everyone signed in. */
export function useWorkspaceSettings() {
  return useQuery({
    queryKey: workspaceKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workspace/settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** After a change every workspace query refetches: the sidebar's name,
 * the rules, the statistics' weeks. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: workspaceKeys.all });
}

export function useUpdateWorkspace() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: WorkspaceChange) => {
      const { data, error, response } = await api.PATCH('/workspace/settings', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useSetLogo() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (file: File) => {
      const { data, error, response } = await api.PUT('/workspace/logo', {
        ...rawBody(file),
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteLogo() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/workspace/logo');
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

export function useStatistics() {
  return useQuery({
    queryKey: workspaceKeys.statistics,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workspace/statistics');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The logo's address; a new logo gets a new one, past every cache. */
export function logoUrl(w: Pick<Workspace, 'logoUpdatedAt'>): string | undefined {
  return w.logoUpdatedAt
    ? `/api/v1/workspace/logo?v=${encodeURIComponent(w.logoUpdatedAt)}`
    : undefined;
}

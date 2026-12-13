// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import type { components } from '../../api/schema.gen';
import { fail } from '../../api/problem';
import { freshly } from '../identity';

export type ScimConnection = components['schemas']['ScimConnection'];
type ScimConnectionToken = components['schemas']['ScimConnectionToken'];

export const scimKeys = { connections: ['scim', 'connections'] as const };

/** Every sign-on provider's provisioning, with its state. */
export function useScimConnections() {
  return useQuery({
    queryKey: scimKeys.connections,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/scim/connections');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: scimKeys.connections });
}

/** Connects a provider; the answer holds its token, shown once. */
export function useConnect() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (providerId: string): Promise<ScimConnectionToken> => {
      const { data, error, response } = await freshly(() =>
        api.POST('/scim/connections', {
          body: { providerId },
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Replaces a connection's token; the old one stops at once. */
export function useRotateToken() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (providerId: string): Promise<ScimConnectionToken> => {
      const { data, error, response } = await freshly(() =>
        api.POST('/scim/connections/{providerId}/token', {
          params: { path: { providerId } },
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Removes a provider's provisioning. */
export function useDisconnect() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (providerId: string) => {
      const { error, response } = await api.DELETE('/scim/connections/{providerId}', {
        params: { path: { providerId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** Hands an existing account to a provider's provisioning under its id
 * for the person. */
export function useAdopt(providerId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, externalId }: { userId: string; externalId: string }) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/scim/connections/{providerId}/adoptions', {
          params: { path: { providerId } },
          body: { userId, externalId },
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['identity'] }),
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';
import { freshly, keyKeys } from '..';

export type ApiKeyRequest = components['schemas']['ApiKeyRequest'];

export function useScopes() {
  return useQuery({
    queryKey: keyKeys.scopes,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/api-key-scopes');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useMyKeys() {
  return useQuery({
    queryKey: keyKeys.mine,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/api-keys');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useCreateMyKey() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: ApiKeyRequest) => {
      const { data, error, response } = await freshly(() => api.POST('/me/api-keys', { body }));
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: keyKeys.mine }),
  });
}

export function useRevokeMyKey() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (keyId: string) => {
      const { error, response } = await api.DELETE('/me/api-keys/{keyId}', {
        params: { path: { keyId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: keyKeys.mine }),
  });
}

export function useAccountKeys(userId: string) {
  return useQuery({
    queryKey: keyKeys.ofAccount(userId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agents/{agentId}/api-keys', {
        params: { path: { agentId: userId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useCreateAccountKey(userId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: ApiKeyRequest) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/agents/{agentId}/api-keys', {
          params: { path: { agentId: userId } },
          body,
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: keyKeys.ofAccount(userId) }),
  });
}

export function useRevokeAccountKey(userId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (keyId: string) => {
      const { error, response } = await api.DELETE('/agents/{agentId}/api-keys/{keyId}', {
        params: { path: { agentId: userId, keyId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: keyKeys.ofAccount(userId) }),
  });
}

/** Ends a connected tool's standing reading for its owner (docs/explanation/mcp-oauth.md);
 * the grant stays. */
export function useEndOwnerAccess() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ userId, keyId }: { userId: string; keyId: string }) => {
      const { error, response } = await api.DELETE(
        '/agents/{agentId}/api-keys/{keyId}/owner-access',
        { params: { path: { agentId: userId, keyId } } },
      );
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: keyKeys.ofAccounts }),
  });
}

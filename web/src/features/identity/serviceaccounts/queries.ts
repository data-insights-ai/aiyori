// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { identityKeys, myServiceAccountKeys } from '..';

/** The signed-in person's own service accounts, disabled ones too. */
export function useMyServiceAccounts() {
  return useQuery({
    queryKey: myServiceAccountKeys,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/service-accounts');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One service account as the admins' list of accounts has it (with its
 * role and provisioning connection), read page by page until it is
 * found; undefined for none. Under the users' key, so every change of
 * the accounts refreshes it. */
export function useServiceAccount(userId: string) {
  return useQuery({
    queryKey: [...identityKeys.users, 'service', userId],
    queryFn: async () => {
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/users', {
          params: { query: { kind: 'service', limit: 200, ...(cursor ? { cursor } : {}) } },
        });
        if (error) fail(error, response);
        const found = data.items.find((u) => u.id === userId);
        if (found) return found;
        cursor = data.nextCursor;
      } while (cursor);
      return null;
    },
  });
}

/** Creates a service account of the person's own: a member, owned by them. */
export function useCreateMyServiceAccount() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (displayName: string) => {
      const { data, error, response } = await api.POST('/service-accounts', {
        body: { displayName, personal: true },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: myServiceAccountKeys }),
  });
}

/** Disables one of the person's own service accounts, which ends its keys. */
export function useDisableMyServiceAccount() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (userId: string) => {
      const { data, error, response } = await api.POST('/me/service-accounts/{userId}/disable', {
        params: { path: { userId } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: myServiceAccountKeys }),
  });
}

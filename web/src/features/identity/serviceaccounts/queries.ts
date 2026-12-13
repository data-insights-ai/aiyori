// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { myServiceAccountKeys } from '..';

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

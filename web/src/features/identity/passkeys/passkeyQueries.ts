// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { identityKeys } from '..';

const mine = [...identityKeys.passkeys, 'mine'] as const;
const of = (userId: string) => [...identityKeys.passkeys, userId] as const;

/** The caller's passkeys, oldest first. */
export function useMyPasskeys(enabled = true) {
  return useQuery({
    queryKey: mine,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/passkeys');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A person's passkeys, for an admin. */
export function useUserPasskeys(userId: string) {
  return useQuery({
    queryKey: of(userId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/users/{userId}/passkeys', {
        params: { path: { userId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

// Removing a passkey ends the sessions it started, so the sessions are
// stale too (the current one may have ended with it).
function useRefresh() {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: identityKeys.passkeys }),
      queryClient.invalidateQueries({ queryKey: identityKeys.sessions }),
      queryClient.invalidateQueries({ queryKey: identityKeys.me }),
    ]);
}

/** Removes one of the caller's passkeys, or, with userId, a person's. */
export function useRemovePasskey(userId?: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (passkeyId: string) => {
      const { error, response } = userId
        ? await api.DELETE('/users/{userId}/passkeys/{passkeyId}', {
            params: { path: { userId, passkeyId } },
          })
        : await api.DELETE('/me/passkeys/{passkeyId}', { params: { path: { passkeyId } } });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

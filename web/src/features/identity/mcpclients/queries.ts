// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';
import { freshly, identityKeys } from '..';

export type OAuthClient = components['schemas']['OAuthClient'];
export type NewOAuthClient = components['schemas']['OAuthClientNew'];

const clientKeys = [...identityKeys.all, 'oauth-clients'] as const;

/** The clients registered in advance. */
export function useOAuthClients() {
  return useQuery({
    queryKey: clientKeys,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/oauth-clients');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Registers a client; it needs an admin's recent sign-in, which "Confirm
 * it's you" asks for. Answers the client and, when confidential, its
 * secret, shown this once. */
export function useRegisterClient() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: NewOAuthClient) => {
      const { data, error, response } = await freshly(() => api.POST('/oauth-clients', { body }));
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: clientKeys }),
  });
}

/** Deletes a client, which ends every grant it holds. */
export function useDeleteClient() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (clientId: string) => {
      const { error, response } = await api.DELETE('/oauth-clients/{clientId}', {
        params: { path: { clientId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: clientKeys }),
  });
}

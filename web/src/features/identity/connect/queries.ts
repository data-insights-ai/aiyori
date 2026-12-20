// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';
import { connectKeys, freshly, keyKeys, myServiceAccountKeys } from '..';

export type OAuthApproval = components['schemas']['OAuthApproval'];
export type OwnerDecision = components['schemas']['OwnerAccessDecision']['decision'];

/** Starts the request an MCP client sent the browser with: the
 * authorization endpoint's query exactly as it came (docs/explanation/mcp-oauth.md). */
export function useStartOAuthRequest() {
  return useMutation({
    mutationFn: async (query: string) => {
      const { data, error, response } = await api.POST('/oauth-requests', { body: { query } });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** What an MCP client asks for, for the consent page. */
export function useOAuthRequest(id: string) {
  return useQuery({
    queryKey: connectKeys.request(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/oauth-requests/{requestId}', {
        params: { path: { requestId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
    retry: false,
  });
}

/** Lets the client act as one of the person's own service accounts; it
 * needs a recent sign-in, which "Confirm it's you" asks for. Answers
 * where the browser goes. */
export function useApproveRequest(id: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: OAuthApproval) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/oauth-requests/{requestId}/approval', {
          params: { path: { requestId: id } },
          body,
        }),
      );
      if (error) fail(error, response);
      return data.redirectTo;
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: myServiceAccountKeys }),
        queryClient.invalidateQueries({ queryKey: keyKeys.ofAccounts }),
      ]),
  });
}

/** Refuses the client; answers where the browser goes. */
export function useRefuseRequest(id: string) {
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/oauth-requests/{requestId}/refusal', {
        params: { path: { requestId: id } },
      });
      if (error) fail(error, response);
      return data.redirectTo;
    },
  });
}

/** The connected tools' requests to read for the person, waiting. */
export function useOwnerAccessRequests() {
  return useQuery({
    queryKey: connectKeys.ownerAccess,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/owner-access-requests');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Answers a tool's request to read for the person; a standing yes
 * needs a recent sign-in, which "Confirm it's you" asks for. */
export function useDecideOwnerAccess() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, decision }: { id: string; decision: OwnerDecision }) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/owner-access-requests/{requestId}/decision', {
          params: { path: { requestId: id } },
          body: { decision },
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: connectKeys.ownerAccess }),
        queryClient.invalidateQueries({ queryKey: keyKeys.ofAccounts }),
      ]),
  });
}

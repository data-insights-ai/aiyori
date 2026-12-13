// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';
import { freshly, identityKeys, signOnKeys } from '..';
import { leaveFor } from '../../../ui/navigation/leave';

export type SignOnProvider = components['schemas']['SignOnProvider'];
export type SignOnRules = components['schemas']['SignOnRules'];
type ProviderCreate = components['schemas']['SignOnProviderCreate'];
type ProviderChange = components['schemas']['SignOnProviderChange'];
type SignOnStart = components['schemas']['SignOnStart'];

/** The providers the sign-in page offers, and whether passkeys are for admins only. */
export function useSignOnOptions(enabled = true) {
  return useQuery({
    queryKey: signOnKeys.options,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** How the invitation of token is accepted: the providers that take it and
 * whether a passkey may (getInviteOptions). */
export function useInviteOptions(token: string) {
  return useQuery({
    queryKey: signOnKeys.invite,
    enabled: token !== '',
    retry: false,
    queryFn: async () => {
      const { data, error, response } = await api.POST('/invites/options', { body: { token } });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Starts signing in with a provider (with an invitation token, accepting it). */
export function useStartSignOn() {
  return useMutation({
    mutationFn: async ({ providerId, start }: { providerId: string; start: SignOnStart }) => {
      const { data, error, response } = await api.POST('/sign-on/providers/{providerId}/start', {
        params: { path: { providerId } },
        body: start,
      });
      if (error) fail(error, response);
      leaveFor(data.url);
    },
  });
}

export function useSignOnProviders() {
  return useQuery({
    queryKey: signOnKeys.providers,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on/providers');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Refreshes what a change of providers or rules shows. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: signOnKeys.all });
}

// useRefreshAll reads the account, its sessions and sign-on again after a
// change that ends sessions.
function useRefreshAll() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: identityKeys.all });
}

export function useCreateProvider() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: ProviderCreate) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/sign-on/providers', { body }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useUpdateProvider() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ providerId, change }: { providerId: string; change: ProviderChange }) => {
      const { data, error, response } = await freshly(() =>
        api.PATCH('/sign-on/providers/{providerId}', {
          params: { path: { providerId } },
          body: change,
        }),
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

// Removing a provider ends the sessions it started, the caller's too if
// it is one of them.
/** What removing a provider takes away, read while its removal is asked. */
export function useProviderRemoval(providerId: string, enabled: boolean) {
  return useQuery({
    queryKey: [...signOnKeys.providers, providerId, 'removal'],
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on/providers/{providerId}/removal', {
        params: { path: { providerId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useDeleteProvider() {
  const refresh = useRefreshAll();
  return useMutation({
    mutationFn: async (providerId: string) => {
      const { error, response } = await api.DELETE('/sign-on/providers/{providerId}', {
        params: { path: { providerId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

export function useSignOnRules() {
  return useQuery({
    queryKey: signOnKeys.rules,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on/rules');
      if (error) fail(error, response);
      return data;
    },
  });
}

// Turning "SSO only" on ends passkey sessions, the caller's own if they
// are no emergency account.
export function useUpdateRules() {
  const refresh = useRefreshAll();
  return useMutation({
    mutationFn: async (body: SignOnRules) => {
      const { data, error, response } = await freshly(() => api.PUT('/sign-on/rules', { body }));
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** What turning "SSO only" on would end, read while it is asked. */
export function useSsoOnlyEffect(enabled: boolean) {
  return useQuery({
    queryKey: [...signOnKeys.rules, 'effect'],
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on/rules/effect');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** The admins who keep their passkeys under "SSO only". */
export function useEmergencyAccounts() {
  return useQuery({
    queryKey: signOnKeys.emergency,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/sign-on/emergency-accounts');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

// Taking someone off the list under "SSO only" ends their passkeys'
// sessions.
export function useSetEmergencyAccounts() {
  const refresh = useRefreshAll();
  return useMutation({
    mutationFn: async (userIds: string[]) => {
      const { data, error, response } = await freshly(() =>
        api.PUT('/sign-on/emergency-accounts', {
          body: { userIds },
        }),
      );
      if (error) fail(error, response);
      return data.userIds;
    },
    onSuccess: refresh,
  });
}

export function useSignOnLinks(enabled = true) {
  return useQuery({
    queryKey: signOnKeys.links,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/sign-on-links');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Starts linking the signed-in account to a provider. */
export function useLinkSignOn() {
  return useMutation({
    mutationFn: async (providerId: string) => {
      const { data, error, response } = await freshly(() =>
        api.POST('/me/sign-on-links', {
          body: { providerId },
        }),
      );
      if (error) fail(error, response);
      leaveFor(data.url);
    },
  });
}

// Removing a link ends the sessions it started (the current one too, if
// it is one).
export function useUnlink() {
  const refresh = useRefreshAll();
  return useMutation({
    mutationFn: async (linkId: string) => {
      const { error, response } = await api.DELETE('/me/sign-on-links/{linkId}', {
        params: { path: { linkId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { billingKeys, modelsKey, type UsageGrouping } from '..';

export type AiProvider = components['schemas']['AiProvider'];
export type AiProviderScope = components['schemas']['AiProviderScope'];
export type AiProviderLimits = components['schemas']['AiProviderLimits'];
export type AiProviderRequest = components['schemas']['AiProviderRequest'];
export type AiPersonLimit = components['schemas']['AiPersonLimit'];
export type AiUsageRow = components['schemas']['AiUsageRow'];
export type AiBillingPolicy = components['schemas']['AiBillingPolicy'];
export type AiSearchModel = components['schemas']['AiSearchModel'];

/** After a change everything billing shows refetches, and so does the
 * model list, which marks the providers with a key. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: billingKeys.all }),
      queryClient.invalidateQueries({ queryKey: modelsKey }),
    ]);
}

export function useAiBilling() {
  return useQuery({
    queryKey: billingKeys.policy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-billing');
      if (error) fail(error, response);
      return data.policy;
    },
  });
}

export function useSetAiBilling() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (policy: AiBillingPolicy) => {
      const { data, error, response } = await api.PUT('/ai-billing', { body: { policy } });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** The keys of a scope the caller manages; a channel's with channelId,
 * every channel's for an admin without it. */
export function useAiProviders(scope: AiProviderScope, channelId?: string) {
  return useQuery({
    queryKey: billingKeys.keys(scope, channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-providers', {
        params: { query: { scope, ...(channelId ? { channelId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useCreateAiProvider() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AiProviderRequest) => {
      const { data, error, response } = await api.POST('/ai-providers', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useReplaceAiProviderSecret(aiProviderId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (key: string) => {
      const { data, error, response } = await api.PUT('/ai-providers/{aiProviderId}/secret', {
        params: { path: { aiProviderId } },
        body: { key },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useSetAiProviderLimits(aiProviderId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AiProviderLimits) => {
      const { data, error, response } = await api.PUT('/ai-providers/{aiProviderId}/limits', {
        params: { path: { aiProviderId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteAiProvider(aiProviderId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/ai-providers/{aiProviderId}', {
        params: { path: { aiProviderId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

export function useAiPersonLimits() {
  return useQuery({
    queryKey: billingKeys.personLimits,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-person-limits');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Sets a person's own limit, or removes it with null. */
export function useSetAiPersonLimit() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ userId, usd }: { userId: string; usd: number | null }) => {
      const params = { path: { userId } };
      if (usd === null) {
        const { error, response } = await api.DELETE('/ai-person-limits/{userId}', { params });
        if (error) fail(error, response);
        return;
      }
      const { error, response } = await api.PUT('/ai-person-limits/{userId}', {
        params,
        body: { monthlyLimitUsd: usd },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

export function useAiUsage(month: string, by: UsageGrouping) {
  return useQuery({
    queryKey: billingKeys.usage(month, by),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-usage', {
        params: { query: { month, by } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The organization's embedding model of the workspace search; undefined
 * while it is off. */
export function useAiSearch() {
  return useQuery({
    queryKey: billingKeys.search,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-search');
      if (error) fail(error, response);
      return data.model ?? null;
    },
  });
}

/** Sets the embedding model, or turns the search off with null. */
export function useSetAiSearch() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (model: AiSearchModel | null) => {
      const { data, error, response } = await api.PUT('/ai-search', {
        body: model ? { model } : {},
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** The embedding models the workspace search can use. */
export function useSearchModels() {
  return useQuery({
    queryKey: [...modelsKey, 'search'],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-models', {
        params: { query: { purpose: 'search' } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

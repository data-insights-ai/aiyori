// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { billingKeys, modelsKey, type UsageGrouping } from '..';

export type AiKey = components['schemas']['AiKey'];
export type AiKeyScope = components['schemas']['AiKeyScope'];
export type AiKeyLimits = components['schemas']['AiKeyLimits'];
export type AiKeyRequest = components['schemas']['AiKeyRequest'];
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
export function useAiKeys(scope: AiKeyScope, channelId?: string) {
  return useQuery({
    queryKey: billingKeys.keys(scope, channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/ai-keys', {
        params: { query: { scope, ...(channelId ? { channelId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useCreateAiKey() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AiKeyRequest) => {
      const { data, error, response } = await api.POST('/ai-keys', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useReplaceAiKeySecret(aiKeyId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (key: string) => {
      const { data, error, response } = await api.PUT('/ai-keys/{aiKeyId}/secret', {
        params: { path: { aiKeyId } },
        body: { key },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useSetAiKeyLimits(aiKeyId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AiKeyLimits) => {
      const { data, error, response } = await api.PUT('/ai-keys/{aiKeyId}/limits', {
        params: { path: { aiKeyId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteAiKey(aiKeyId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/ai-keys/{aiKeyId}', {
        params: { path: { aiKeyId } },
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

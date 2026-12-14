// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryKey,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type Webhook = components['schemas']['Webhook'];
export type WebhookRequest = components['schemas']['WebhookRequest'];
export type WebhookChange = components['schemas']['WebhookChange'];
export type Delivery = components['schemas']['Delivery'];
export type DeliveryList = components['schemas']['DeliveryList'];

// Realtime events (the feature's realtime.ts) invalidate these keys; nothing polls.
export const integrationKeys = {
  all: ['integrations'] as const,
  webhooks: (channelId: string) => ['integrations', 'webhooks', channelId] as const,
  deliveries: (webhookId: string) => ['integrations', 'deliveries', webhookId] as const,
  /** Every channel's command list; `commands(id)` is one channel's. */
  allCommands: ['integrations', 'commands'] as const,
  commands: (channelId: string) => ['integrations', 'commands', channelId] as const,
  slashCommands: ['integrations', 'slash-commands'] as const,
  commandDeliveries: (commandId: string) =>
    ['integrations', 'command-deliveries', commandId] as const,
  accountWebhook: (accountId: string) => ['integrations', 'account-webhook', accountId] as const,
};

/** How many deliveries a page of a log holds. */
const deliveryPage = 20;

export function useWebhooks(channelId: string) {
  return useQuery({
    queryKey: integrationKeys.webhooks(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/webhooks', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A delivery log, newest first, by pages of `deliveryPage`; `fetchPage`
 * gets the page a cursor names. Webhooks and slash commands share it. */
export function useDeliveryLog(
  queryKey: readonly string[],
  fetchPage: (query: { limit: number; cursor?: string }) => Promise<DeliveryList>,
) {
  return useInfiniteQuery({
    queryKey,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      fetchPage({ limit: deliveryPage, ...(pageParam === undefined ? {} : { cursor: pageParam }) }),
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** An outgoing webhook's deliveries. */
export function useWebhookDeliveries(webhookId: string) {
  return useDeliveryLog(integrationKeys.deliveries(webhookId), async (query) => {
    const { data, error, response } = await api.GET('/webhooks/{webhookId}/deliveries', {
      params: { path: { webhookId }, query },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** A change that makes `key` refetch: a channel's webhooks, its share
 * (shares) or its meeting feeds (meetings). */
export function useRefetchingMutation<T, R>(key: QueryKey, run: (input: T) => Promise<R>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: key }),
  });
}

/** A change to a channel's webhooks; the list refetches. */
function useWebhookMutation<T, R>(channelId: string, run: (input: T) => Promise<R>) {
  return useRefetchingMutation(integrationKeys.webhooks(channelId), run);
}

export function useCreateWebhook(channelId: string) {
  return useWebhookMutation(channelId, async (body: WebhookRequest) => {
    const { data, error, response } = await api.POST('/channels/{channelId}/webhooks', {
      params: { path: { channelId } },
      body,
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useUpdateWebhook(channelId: string) {
  return useWebhookMutation(
    channelId,
    async ({ webhookId, change }: { webhookId: string; change: WebhookChange }) => {
      const { data, error, response } = await api.PATCH('/webhooks/{webhookId}', {
        params: { path: { webhookId } },
        body: change,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useRotateWebhook(channelId: string) {
  return useWebhookMutation(channelId, async (webhookId: string) => {
    const { data, error, response } = await api.POST('/webhooks/{webhookId}/secret', {
      params: { path: { webhookId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** Resumes a paused webhook; the caller becomes its creator. */
export function useResumeWebhook(channelId: string) {
  return useWebhookMutation(channelId, async (webhookId: string) => {
    const { data, error, response } = await api.POST('/webhooks/{webhookId}/resume', {
      params: { path: { webhookId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useDeleteWebhook(channelId: string) {
  return useWebhookMutation(channelId, async (webhookId: string) => {
    const { error, response } = await api.DELETE('/webhooks/{webhookId}', {
      params: { path: { webhookId } },
    });
    if (error) fail(error, response);
  });
}

/** Trigger words as typed, separated by commas. */
export function parseWords(text: string): string[] {
  return text
    .split(',')
    .map((w) => w.trim())
    .filter((w) => w !== '');
}

export type AccountWebhook = components['schemas']['AccountWebhook'];

/** A service account's webhook; null when it has none. */
export function useAccountWebhook(accountId: string) {
  return useQuery({
    queryKey: integrationKeys.accountWebhook(accountId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/service-accounts/{userId}/webhook', {
        params: { path: { userId: accountId } },
      });
      if (response.status === 404) return null;
      if (error) fail(error, response);
      return data;
    },
  });
}

/** A change to a service account's webhook; it refetches. */
function useAccountWebhookMutation<T, R>(accountId: string, run: (input: T) => Promise<R>) {
  return useRefetchingMutation(integrationKeys.accountWebhook(accountId), run);
}

/** Creates the webhook, with its secret shown once, or gives it a new URL. */
export function useSetAccountWebhook(accountId: string) {
  return useAccountWebhookMutation(
    accountId,
    async (body: { url: string; bearerToken?: string }) => {
      const { data, error, response } = await api.PUT('/service-accounts/{userId}/webhook', {
        params: { path: { userId: accountId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useRotateAccountWebhook(accountId: string) {
  return useAccountWebhookMutation(accountId, async () => {
    const { data, error, response } = await api.POST('/service-accounts/{userId}/webhook/secret', {
      params: { path: { userId: accountId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useDeleteAccountWebhook(accountId: string) {
  return useAccountWebhookMutation(accountId, async () => {
    const { error, response } = await api.DELETE('/service-accounts/{userId}/webhook', {
      params: { path: { userId: accountId } },
    });
    if (error) fail(error, response);
  });
}

/** A service account's webhook's deliveries, under its webhook's key, which
 * delivery.updated names. */
export function useAccountWebhookDeliveries(accountId: string, webhookId: string) {
  return useDeliveryLog(integrationKeys.deliveries(webhookId), async (query) => {
    const { data, error, response } = await api.GET(
      '/service-accounts/{userId}/webhook/deliveries',
      { params: { path: { userId: accountId }, query } },
    );
    if (error) fail(error, response);
    return data;
  });
}

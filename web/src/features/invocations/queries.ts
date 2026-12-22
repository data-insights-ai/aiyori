// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  useInfiniteQuery,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type ChannelAgentAccess = components['schemas']['ChannelAgentAccess'];
export type AgentPolicy = components['schemas']['AgentPolicy'];
export type InvocationGrant = components['schemas']['InvocationGrant'];
export type AgentNotice = components['schemas']['AgentNotice'];
export type Invocation = components['schemas']['ExportedInvocation'];
export type Agent = components['schemas']['Agent'];
/** Who may ask an outside agent where it is no member, its opt-in's
 * choice; `nobody` is no opt-in at all. */
export type AgentAskers = components['schemas']['AgentAskers'] | 'nobody';

/** The version of the invocation envelope this build opts agents in to;
 * the server refuses any other. */
export const envelopeVersion = 1;

// Realtime events (realtime.ts) invalidate these keys; nothing polls.
export const invocationKeys = {
  all: ['invocations'] as const,
  settings: ['invocations', 'settings'] as const,
  /** Every agent the caller sees. */
  agents: ['invocations', 'agents'] as const,
  /** Every conversation's rules; `access(id)` is one's. */
  allAccess: ['invocations', 'access'] as const,
  access: (channelId: string) => ['invocations', 'access', channelId] as const,
  notice: (agentId: string) => ['invocations', 'notice', agentId] as const,
  envelope: (agentId: string) => ['invocations', 'envelope', agentId] as const,
  /** The caps with their use in the last hour (Limits). */
  use: ['invocations', 'use'] as const,
  /** Every log: the admins' and each owner's. */
  logs: ['invocations', 'log'] as const,
  log: (agentId: string | undefined) => ['invocations', 'log', agentId ?? 'all'] as const,
  ownLog: (agentId: string) => ['invocations', 'log', 'own', agentId] as const,
};

/** Whether the workspace lets agents be mentioned where they are no member. */
export function useAgentSettings() {
  return useQuery({
    queryKey: invocationKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Turns the workspace's switch, for an admin. */
export function useSetAgentSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (on: boolean) => {
      const { data, error, response } = await api.PUT('/agent-settings', {
        body: { mentionWithoutMembership: on },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      queryClient.setQueryData(invocationKeys.settings, data);
      return queryClient.invalidateQueries({ queryKey: invocationKeys.allAccess });
    },
  });
}

/** What a conversation allows agents that are no member; none for an
 * encrypted one, which admits none (`enabled` false). */
export function useChannelAgentAccess(channelId: string, enabled = true) {
  return useQuery({
    queryKey: invocationKeys.access(channelId),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/agent-access', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** A change of a conversation's rules; they refetch. */
function useAccessMutation<T>(channelId: string, run: (input: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: invocationKeys.access(channelId) }),
  });
}

/** Turns mention without membership off in a conversation, or back on. */
export function useSwitchConversation(channelId: string) {
  return useAccessMutation(channelId, async (off: boolean) => {
    const { error, response } = await api.PUT('/channels/{channelId}/agent-switch', {
      params: { path: { channelId } },
      body: { off },
    });
    if (error) fail(error, response);
  });
}

/** Sets an agent's grant in a channel, or returns it to the default
 * (`grant` undefined). */
export function useSetPolicy(channelId: string) {
  return useAccessMutation(
    channelId,
    async ({
      agentId,
      grant,
      documents,
    }: {
      agentId: string;
      grant: InvocationGrant | undefined;
      documents: boolean;
    }) => {
      const path = { channelId, agentId };
      if (grant === undefined) {
        const { error, response } = await api.DELETE(
          '/channels/{channelId}/agent-policies/{agentId}',
          { params: { path } },
        );
        if (error) fail(error, response);
        return;
      }
      const { error, response } = await api.PUT('/channels/{channelId}/agent-policies/{agentId}', {
        params: { path },
        body: { grant, documents },
      });
      if (error) fail(error, response);
    },
  );
}

/** The caller's yes to an agent in a direct or group conversation, or
 * its withdrawal (`yes` false). */
export function useConsent(channelId: string) {
  return useAccessMutation(
    channelId,
    async ({ agentId, yes }: { agentId: string; yes: boolean }) => {
      const params = { path: { channelId, agentId } };
      const { error, response } = yes
        ? await api.PUT('/channels/{channelId}/agent-consents/{agentId}', { params })
        : await api.DELETE('/channels/{channelId}/agent-consents/{agentId}', { params });
      if (error) fail(error, response);
    },
  );
}

/** The host each outside agent sends to, and whether the caller must be
 * told before asking it. */
export function useAgentNotices(agentIds: readonly string[]) {
  return useQueries({
    queries: agentIds.map((agentId) => ({
      queryKey: invocationKeys.notice(agentId),
      queryFn: async () => {
        const { data, error, response } = await api.GET('/agents/{agentId}/notice', {
          params: { path: { agentId } },
        });
        if (error) fail(error, response);
        return data;
      },
    })),
  });
}

/** Records that the caller was told the host. */
export function useAcknowledgeNotice() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async ({ agentId, host }: { agentId: string; host: string }) => {
      const { data, error, response } = await api.PUT('/agents/{agentId}/notice', {
        params: { path: { agentId } },
        body: { host },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: (_data, _error, { agentId }) =>
      queryClient.invalidateQueries({ queryKey: invocationKeys.notice(agentId) }),
  });
}

/** The owner's opt-in of a service account to the envelope; null without one. */
export function useAgentEnvelope(agentId: string) {
  return useQuery({
    queryKey: invocationKeys.envelope(agentId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agents/{agentId}/envelope', {
        params: { path: { agentId } },
      });
      if (response.status === 404) return null;
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Opts the agent in to the envelope for `askers`, or changes who they
 * are, or out of it (`nobody`). Its runtime and who may ask it change with
 * it, so the users refetch through `profile`'s events too. */
export function useSetEnvelope(agentId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (askers: AgentAskers) => {
      const params = { path: { agentId } };
      const { error, response } =
        askers !== 'nobody'
          ? await api.PUT('/agents/{agentId}/envelope', {
              params,
              body: { version: envelopeVersion, askers },
            })
          : await api.DELETE('/agents/{agentId}/envelope', { params });
      if (error) fail(error, response);
    },
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: invocationKeys.envelope(agentId) }),
        queryClient.invalidateQueries({ queryKey: ['identity'] }),
      ]),
  });
}

/** How many invocations a page of a log holds. */
const logPage = 25;

/** The query of a log's page after `cursor`. */
const pageAfter = (cursor: string | undefined) => ({
  limit: logPage,
  ...(cursor ? { cursor } : {}),
});

/** Every agent the caller sees, whatever its runtime (listAgents), a
 * page at a time: the assistants first, then the service accounts. */
export function useAgents() {
  return useInfiniteQuery({
    queryKey: invocationKeys.agents,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/agents', {
        params: { query: pageAfter(pageParam) },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** Every agent's invocations, for an admin, newest first; one agent's
 * with `agentId`. */
export function useInvocationLog(agentId?: string) {
  return useInfiniteQuery({
    queryKey: invocationKeys.log(agentId),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/agent-invocations', {
        params: { query: { ...pageAfter(pageParam), ...(agentId ? { agentId } : {}) } },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** The invocations of an agent the caller owns, newest first. */
export function useOwnInvocationLog(agentId: string) {
  return useInfiniteQuery({
    queryKey: invocationKeys.ownLog(agentId),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/agents/{agentId}/invocations', {
        params: { path: { agentId }, query: pageAfter(pageParam) },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

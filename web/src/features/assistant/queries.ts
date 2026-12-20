// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { everyAgent, identityKeys, useIsGuest } from '../identity';

export type Assistant = components['schemas']['HostedAgent'];
type Agent = components['schemas']['Agent'];
/** A new hosted agent: its name and owner beside its settings, as
 * createAgent takes them. */
export type AssistantRequest = components['schemas']['HostedAgentSettings'] &
  Pick<components['schemas']['AgentRequest'], 'displayName' | 'owner'>;
export type AssistantChange = components['schemas']['HostedAgentChange'];
export type StreamedAnswer = components['schemas']['CommandAnswer'];
export type UsageGrouping = 'person' | 'channel' | 'model';
type AiProviderScope = components['schemas']['AiProviderScope'];
type AgentScope = components['schemas']['AgentScope'];

export const assistantKeys = {
  all: ['assistant'] as const,
  list: ['assistant', 'list'] as const,
  /** The organization's instructions for every assistant (agent_instructions.changed). */
  instructions: ['assistant', 'instructions'] as const,
  /** The model list, which marks the providers with a key. */
  models: ['assistant', 'models'] as const,
  /** The organization's caps on always-allow rules (agent_trust_policy.changed). */
  trustPolicy: ['assistant', 'trust-policy'] as const,
  /** Every scope's hooks (hook.changed). */
  allHooks: ['assistant', 'hooks'] as const,
  hooks: (scope: string, ownerId: string) => ['assistant', 'hooks', scope, ownerId] as const,
  /** A channel's event rules (event_rule.updated). */
  eventRules: (channelId: string) => ['assistant', 'event-rules', channelId] as const,
  /** The caller's tool calls that wait for them (agent.confirmation.updated). */
  confirmations: ['assistant', 'confirmations'] as const,
  /** The caller's rating of each answer (answer.rated). */
  ratings: ['assistant', 'ratings'] as const,
  rating: (answerId: string) => ['assistant', 'ratings', answerId] as const,
  /** An assistant's versions with their results (agent_results.updated). */
  versions: (agentId: string) => ['assistant', 'versions', agentId] as const,
  /** An assistant's evaluation sets (evaluation_set.updated). */
  evaluationSets: (agentId: string) => ['assistant', 'evaluation-sets', agentId] as const,
  /** An assistant's evaluations, the list and each one (evaluation.updated). */
  evaluations: (agentId: string) => ['assistant', 'evaluations', agentId] as const,
  /** An assistant's private answer to a person: a command's or a translation (command.answer.updated). */
  /** What each assistant can do (its settings, rules, skills, connectors). */
  allCapabilities: ['assistant', 'capabilities'] as const,
  capabilities: (agentId: string, channelId?: string) =>
    ['assistant', 'capabilities', agentId, channelId ?? ''] as const,
  commandAnswer: (answerId: string) => ['assistant', 'command-answer', answerId] as const,
};

/** The model list's key, which ai_key.updated makes stale too. */
export const modelsKey = assistantKeys.models;

/** The keys of skills' queries, which skill.updated makes stale. */
export const skillKeys = {
  all: ['skills'] as const,
  lists: ['skills', 'list'] as const,
  list: (scope: AgentScope, ownerId?: string) => ['skills', 'list', scope, ownerId ?? ''] as const,
  one: (id: string) => ['skills', 'one', id] as const,
};

/** The keys of the skill proposals that wait for the person;
 * skill_proposal.updated makes them stale, and so does a skill's change,
 * whose deletion takes its proposals along. */
export const skillProposalKeys = {
  all: ['skill-proposals'] as const,
  list: ['skill-proposals', 'list'] as const,
  one: (id: string) => ['skill-proposals', 'one', id] as const,
};

/** The keys of billing's queries; ai_key.updated makes the keys stale. */
export const billingKeys = {
  all: ['billing'] as const,
  policy: ['billing', 'policy'] as const,
  allKeys: ['billing', 'keys'] as const,
  keys: (scope: AiProviderScope, channelId?: string) =>
    ['billing', 'keys', scope, channelId ?? ''] as const,
  personLimits: ['billing', 'person-limits'] as const,
  search: ['billing', 'search'] as const,
  /** Every month's usage (ai_usage.changed). */
  allUsage: ['billing', 'usage'] as const,
  usage: (month: string, by: UsageGrouping) => ['billing', 'usage', month, by] as const,
  /** The runs per person with their use in the last hour (Limits). */
  runUse: ['billing', 'run-use'] as const,
};

/** The hosted agents the caller sees, with their settings: the
 * organization's, their own, and for admins everyone's; every page of
 * listAgents. */
export function useAssistants() {
  const guest = useIsGuest();
  return useQuery({
    queryKey: assistantKeys.list,
    enabled: !guest,
    queryFn: async () => (await everyAgent()).flatMap((a) => (a.hosted ? [a.hosted] : [])),
  });
}

/** One hosted agent with its settings (getAgent), under the list's key
 * so every change of an agent refreshes it. */
export function useAssistant(agentId: string) {
  return useQuery({
    queryKey: [...assistantKeys.list, agentId],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agents/{agentId}', {
        params: { path: { agentId } },
      });
      if (error) fail(error, response);
      return hosted(data);
    },
  });
}

/** The settings of the agent an operation answered, which is hosted. */
function hosted(a: Agent): Assistant {
  if (!a.hosted) throw new Error(`agent ${a.id} is not hosted`);
  return a.hosted;
}

/** What an assistant can do when the caller asks it: directly, or
 * mentioned in channelId, a channel they are a member of. */
export function useAssistantCapabilities(agentId: string, channelId?: string) {
  return useQuery({
    queryKey: assistantKeys.capabilities(agentId, channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agents/{agentId}/capabilities', {
        params: { path: { agentId: agentId }, query: channelId ? { channelId } : {} },
      });
      if (error) fail(error, response);
      if (!data.hosted) throw new Error(`agent ${agentId} is not hosted`);
      return data.hosted;
    },
  });
}

/** The configured provider, whether its key is in place, and its models. */
export function useAssistantModels() {
  const guest = useIsGuest();
  return useQuery({
    queryKey: assistantKeys.models,
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-models');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** After a change the list refetches, and so do the directory and the
 * accounts, which show an assistant's name, initials and state. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: assistantKeys.list }),
      queryClient.invalidateQueries({ queryKey: identityKeys.all }),
    ]);
}

export function useCreateAssistant() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async ({ displayName, owner, ...settings }: AssistantRequest) => {
      const { data, error, response } = await api.POST('/agents', {
        body: { runtime: 'hosted', displayName, owner, hosted: settings },
      });
      if (error) fail(error, response);
      return hosted(data);
    },
    onSuccess: refresh,
  });
}

export function useUpdateAssistant(agentId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AssistantChange) => {
      const { data, error, response } = await api.PATCH('/agents/{agentId}', {
        params: { path: { agentId: agentId } },
        body: { hosted: body },
      });
      if (error) fail(error, response);
      return hosted(data);
    },
    onSuccess: refresh,
  });
}

/** Disables (true) or enables (false) an assistant. */
export function useSetAssistantDisabled(agentId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (disabled: boolean) => {
      const path = disabled ? '/agents/{agentId}/disable' : '/agents/{agentId}/enable';
      const { data, error, response } = await api.POST(path, {
        params: { path: { agentId: agentId } },
      });
      if (error) fail(error, response);
      return hosted(data);
    },
    onSuccess: refresh,
  });
}

/** An assistant's private answer to the caller, to a command or a
 * translation, refetched on each "command.answer.updated"; null once it
 * is no longer kept. */
export function useCommandAnswer(answerId: string | undefined) {
  return useQuery({
    queryKey: assistantKeys.commandAnswer(answerId ?? ''),
    enabled: answerId !== undefined,
    queryFn: async (): Promise<StreamedAnswer | null> => {
      const { data, error, response } = await api.GET('/command-answers/{answerId}', {
        params: { path: { answerId: answerId ?? '' } },
      });
      if (response.status === 404) return null;
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Deletes a command's answer the caller has read at once; one that is
 * gone already is no error. */
export function useDismissCommandAnswer() {
  return useMutation({
    mutationFn: async (answerId: string) => {
      const { error, response } = await api.DELETE('/command-answers/{answerId}', {
        params: { path: { answerId } },
      });
      if (error) fail(error, response);
    },
  });
}

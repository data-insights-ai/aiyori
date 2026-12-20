// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { identityKeys, useIsGuest } from '../identity';

export type Assistant = components['schemas']['Assistant'];
export type AssistantRequest = components['schemas']['AssistantRequest'];
export type AssistantChange = components['schemas']['AssistantChange'];
export type StreamedAnswer = components['schemas']['CommandAnswer'];
export type UsageGrouping = 'person' | 'channel' | 'model';
type AiProviderScope = components['schemas']['AiProviderScope'];
type AgentScope = components['schemas']['AgentScope'];

export const assistantKeys = {
  all: ['assistant'] as const,
  list: ['assistant', 'list'] as const,
  /** The organization's instructions for every assistant (assistant_instructions.changed). */
  instructions: ['assistant', 'instructions'] as const,
  /** The model list, which marks the providers with a key. */
  models: ['assistant', 'models'] as const,
  /** The organization's caps on always-allow rules (assistant_trust_policy.changed). */
  trustPolicy: ['assistant', 'trust-policy'] as const,
  /** Every scope's hooks (hook.changed). */
  allHooks: ['assistant', 'hooks'] as const,
  hooks: (scope: string, ownerId: string) => ['assistant', 'hooks', scope, ownerId] as const,
  /** A channel's event rules (event_rule.updated). */
  eventRules: (channelId: string) => ['assistant', 'event-rules', channelId] as const,
  /** The caller's tool calls that wait for them (assistant.confirmation.updated). */
  confirmations: ['assistant', 'confirmations'] as const,
  /** The caller's rating of each answer (answer.rated). */
  ratings: ['assistant', 'ratings'] as const,
  rating: (answerId: string) => ['assistant', 'ratings', answerId] as const,
  /** An assistant's versions with their results (assistant_results.updated). */
  versions: (assistantId: string) => ['assistant', 'versions', assistantId] as const,
  /** An assistant's evaluation sets (evaluation_set.updated). */
  evaluationSets: (assistantId: string) => ['assistant', 'evaluation-sets', assistantId] as const,
  /** An assistant's evaluations, the list and each one (evaluation.updated). */
  evaluations: (assistantId: string) => ['assistant', 'evaluations', assistantId] as const,
  /** An assistant's private answer to a person: a command's or a translation (command.answer.updated). */
  /** What each assistant can do (its settings, rules, skills, connectors). */
  allCapabilities: ['assistant', 'capabilities'] as const,
  capabilities: (assistantId: string, channelId?: string) =>
    ['assistant', 'capabilities', assistantId, channelId ?? ''] as const,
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

/** The assistants the caller sees: the organization's, their own, and for
 * admins everyone's. */
export function useAssistants() {
  const guest = useIsGuest();
  return useQuery({
    queryKey: assistantKeys.list,
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistants');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** What an assistant can do when the caller asks it: directly, or
 * mentioned in channelId, a channel they are a member of. */
export function useAssistantCapabilities(assistantId: string, channelId?: string) {
  return useQuery({
    queryKey: assistantKeys.capabilities(assistantId, channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistants/{assistantId}/capabilities', {
        params: { path: { assistantId }, query: channelId ? { channelId } : {} },
      });
      if (error) fail(error, response);
      return data;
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
      const { data, error, response } = await api.GET('/assistant-models');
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
    mutationFn: async (body: AssistantRequest) => {
      const { data, error, response } = await api.POST('/assistants', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useUpdateAssistant(assistantId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: AssistantChange) => {
      const { data, error, response } = await api.PATCH('/assistants/{assistantId}', {
        params: { path: { assistantId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

/** Disables (true) or enables (false) an assistant. */
export function useSetAssistantDisabled(assistantId: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (disabled: boolean) => {
      const path = disabled
        ? '/assistants/{assistantId}/disable'
        : '/assistants/{assistantId}/enable';
      const { data, error, response } = await api.POST(path, { params: { path: { assistantId } } });
      if (error) fail(error, response);
      return data;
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

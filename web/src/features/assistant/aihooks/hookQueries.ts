// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { assistantKeys } from '..';

export type AssistantHook = components['schemas']['AgentHook'];
export type AssistantHookRequest = components['schemas']['AgentHookRequest'];
export type AgentScope = components['schemas']['AgentScope'];
export type AssistantHookAction = components['schemas']['AgentHookAction'];
export type AssistantConfirmation = components['schemas']['AgentConfirmation'];

/** The rule hooks of a scope, in the order they run; ownerId names the
 * channel or assistant. */
/** enabled false holds the query (a guest has no rules). */
export function useAssistantHooks(scope: AgentScope, ownerId?: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: assistantKeys.hooks(scope, ownerId ?? ''),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-hooks', {
        params: { query: { scope, ...(ownerId ? { ownerId } : {}) } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useRefreshHooks() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: assistantKeys.allHooks });
}

export function useCreateAssistantHook() {
  const refresh = useRefreshHooks();
  return useMutation({
    mutationFn: async (body: AssistantHookRequest) => {
      const { data, error, response } = await api.POST('/agent-hooks', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useDeleteAssistantHook() {
  const refresh = useRefreshHooks();
  return useMutation({
    mutationFn: async (hookId: string) => {
      const { error, response } = await api.DELETE('/agent-hooks/{hookId}', {
        params: { path: { hookId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** The caller's tool calls that wait for them to confirm. */
export function useAssistantConfirmations() {
  const guest = useIsGuest();
  return useQuery({
    queryKey: assistantKeys.confirmations,
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-confirmations');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A person's decision: confirm or refuse, and for a script that asks to
 * read the conversation (readsChannel) whether it may. The call it
 * decides goes with it (callHash). */
export type Decision = Omit<components['schemas']['AgentConfirmationDecision'], 'callHash'>;

/** Confirms (true) or refuses (false) the call shown to the caller: the
 * decision names it by its hash, so one changed since is refused. */
export function useDecideConfirmation(confirmation: AssistantConfirmation) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (decision: Decision) => {
      const { data, error, response } = await api.PUT(
        '/agent-confirmations/{confirmationId}/decision',
        {
          params: { path: { confirmationId: confirmation.id } },
          body: { ...decision, callHash: confirmation.callHash },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assistantKeys.confirmations }),
  });
}

/** The channels or assistants with rule hooks the caller manages, with
 * how many each, the most first. */
export function useHookOwners(scope: 'channel' | 'agent') {
  return useQuery({
    queryKey: [...assistantKeys.allHooks, 'owners', scope],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-hooks/owners', {
        params: { query: { scope } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { acceptProposal, rejectProposal, useDecision, useProposals } from '../../notify';
import { assistantKeys } from '..';

export type AssistantHook = components['schemas']['AssistantHook'];
export type AssistantHookRequest = components['schemas']['AssistantHookRequest'];
export type AssistantHookScope = components['schemas']['AssistantHookScope'];
export type AssistantHookAction = components['schemas']['AssistantHookAction'];
export type AssistantConfirmation = components['schemas']['AssistantConfirmation'];

/** The rule hooks of a scope, in the order they run; ownerId names the
 * channel or assistant. */
/** enabled false holds the query (a guest has no rules). */
export function useAssistantHooks(scope: AssistantHookScope, ownerId?: string, enabled = true) {
  return useQuery({
    enabled,
    queryKey: assistantKeys.hooks(scope, ownerId ?? ''),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-hooks', {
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
      const { data, error, response } = await api.POST('/assistant-hooks', { body });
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
      const { error, response } = await api.DELETE('/assistant-hooks/{hookId}', {
        params: { path: { hookId } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

/** The caller's tool calls that wait for them to confirm, among their
 * proposals (kind toolCall). */
export function useAssistantConfirmations() {
  const guest = useIsGuest();
  const q = useProposals('toolCall', !guest);
  return { ...q, data: q.data?.map((p) => p.details as unknown as AssistantConfirmation) };
}

/** A person's decision: confirm or refuse, and for a script that asks to
 * read the conversation (readChannel) whether it may. */
export type Decision = Omit<
  components['schemas']['AssistantConfirmationAcceptance'],
  'callHash'
> & { confirm: boolean };

/** Confirms (accepts) or refuses (rejects) the call shown to the caller:
 * a confirmation names it by its hash, so one changed since is refused. */
export function useDecideConfirmation(confirmation: AssistantConfirmation) {
  return useDecision(async ({ confirm, ...decision }: Decision) => {
    if (confirm)
      await acceptProposal(confirmation.id, { ...decision, callHash: confirmation.callHash });
    else await rejectProposal(confirmation.id);
  });
}

/** The channels or assistants with rule hooks the caller manages, with
 * how many each, the most first. */
export function useHookOwners(scope: 'channel' | 'assistant') {
  return useQuery({
    queryKey: [...assistantKeys.allHooks, 'owners', scope],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-hooks/owners', {
        params: { query: { scope } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

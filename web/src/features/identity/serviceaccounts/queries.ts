// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { fail } from '../../../api/problem';
import { everyAgent, identityKeys, myServiceAccountKeys, useMe } from '..';

/** The signed-in person's own outside agents, disabled ones too: every
 * page of listAgents, which holds them beside the hosted ones. */
export function useMyServiceAccounts() {
  const me = useMe().data?.id;
  return useQuery({
    queryKey: [...myServiceAccountKeys, me ?? ''],
    enabled: me !== undefined,
    queryFn: async () =>
      (await everyAgent()).filter((a) => a.runtime === 'external' && a.ownerId === me),
  });
}

/** One outside agent as the admins' list of accounts has it (with its
 * role), read page by page until it is found; undefined for none. Under
 * the users' key, so every change of the accounts refreshes it. */
export function useServiceAccount(userId: string) {
  return useQuery({
    queryKey: [...identityKeys.users, 'agent', userId],
    queryFn: async () => {
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/users', {
          params: { query: { kind: 'agent', limit: 200, ...(cursor ? { cursor } : {}) } },
        });
        if (error) fail(error, response);
        const found = data.items.find((u) => u.id === userId);
        if (found) return found;
        cursor = data.nextCursor;
      } while (cursor);
      return null;
    },
  });
}

/** What creates an outside agent: its name, owner, and for the
 * organization's its role. */
export interface ExternalAgentRequest {
  displayName: string;
  owner: components['schemas']['AgentOwner'];
  role?: components['schemas']['Role'];
}

/** Refreshes one's own outside agents and the accounts after a change. */
function useAgentsChanged() {
  const queryClient = useQueryClient();
  return () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: myServiceAccountKeys }),
      queryClient.invalidateQueries({ queryKey: identityKeys.users }),
    ]);
}

/** Creates an outside agent: the person's own (a member) or the
 * organization's. */
export function useCreateExternalAgent() {
  const changed = useAgentsChanged();
  return useMutation({
    mutationFn: async (body: ExternalAgentRequest) => {
      const { data, error, response } = await api.POST('/agents', {
        body: { runtime: 'external', ...body },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: changed,
  });
}

/** Disables an outside agent, which ends its keys, or enables it again
 * (an admin only). */
export function useSetAgentDisabled() {
  const changed = useAgentsChanged();
  return useMutation({
    mutationFn: async ({ agentId, disabled }: { agentId: string; disabled: boolean }) => {
      const params = { path: { agentId } };
      const { data, error, response } = disabled
        ? await api.POST('/agents/{agentId}/disable', { params })
        : await api.POST('/agents/{agentId}/enable', { params });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: changed,
  });
}

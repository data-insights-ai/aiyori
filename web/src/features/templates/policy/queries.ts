// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { templateKeys } from '../queries';

export type Policy = components['schemas']['AgentTemplatePolicy'];
export type PolicyChange = components['schemas']['AgentTemplatePolicyChange'];

/** The policy, which admins alone read, with every shipped template. */
export function useTemplatePolicy() {
  return useQuery({
    queryKey: templateKeys.policy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/agent-template-policy');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the policy from the version read; a 409 means another admin
 * changed it meanwhile. */
export function useSetTemplatePolicy() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: PolicyChange) => {
      const { data, error, response } = await api.PUT('/agent-template-policy', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: async (data) => {
      client.setQueryData(templateKeys.policy, data);
      await client.invalidateQueries({ queryKey: templateKeys.list });
    },
  });
}

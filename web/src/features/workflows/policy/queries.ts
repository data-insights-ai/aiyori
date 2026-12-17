// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { workflowKeys } from '../queries';

export type WorkflowPolicy = components['schemas']['WorkflowPolicy'];
export type WorkflowPolicyChange = components['schemas']['WorkflowPolicyChange'];

/** The workspace's policy for workflows with the operator's ceilings;
 * admins alone read it. */
export function useWorkflowPolicy() {
  return useQuery({
    queryKey: workflowKeys.policy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflow-policy');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the policy from the version read; a 409 means another admin
 * changed it meanwhile. */
export function useSetWorkflowPolicy() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: WorkflowPolicyChange) => {
      const { data, error, response } = await api.PUT('/workflow-policy', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      client.setQueryData(workflowKeys.policy, data);
    },
  });
}

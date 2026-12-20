// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { type Workflow, workflowKeys } from '../queries';

// What a workflow holds for its webhook trigger and its calls. Its key
// sits under the workflow's, so workflow.changed refreshes it too.
const endpointsKey = (id: string) => [...workflowKeys.workflow(id), 'endpoints'] as const;

export function useWorkflowEndpoints(w: Workflow) {
  return useQuery({
    queryKey: endpointsKey(w.id),
    enabled: w.manageable,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows/{workflowId}/endpoints', {
        params: { path: { workflowId: w.id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

function useRefreshed(w: Workflow) {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: endpointsKey(w.id) });
}

/** A new webhook URL with its token, shown once. */
export function useRotateWebhookToken(w: Workflow) {
  const refresh = useRefreshed(w);
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/workflows/{workflowId}/webhook-token', {
        params: { path: { workflowId: w.id } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: refresh,
  });
}

/** A new signing secret, shown once. */
export function useRotateSigningSecret(w: Workflow) {
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/workflows/{workflowId}/signing-secret', {
        params: { path: { workflowId: w.id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Sets or removes ('') the bearer token sent to one URL. */
export function useSetBearerToken(w: Workflow) {
  const refresh = useRefreshed(w);
  return useMutation({
    mutationFn: async (body: { url: string; bearerToken: string }) => {
      const { data, error, response } = await api.PUT('/workflows/{workflowId}/bearer-token', {
        params: { path: { workflowId: w.id } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: refresh,
  });
}

/** Lets the current version's calls send without asking. */
export function useConfirmCalls(w: Workflow) {
  const refresh = useRefreshed(w);
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/workflows/{workflowId}/confirm', {
        params: { path: { workflowId: w.id } },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: refresh,
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useSettled } from '../../../ui/settled';
import { type Workflow, workflowKeys } from '../queries';

export type WorkflowRequest = components['schemas']['WorkflowRequest'];

/**
 * validateWorkflow on the draft once typing pauses: its problems by
 * field and what the policy allows whoever writes it. The answer of the
 * draft before stays while the next is asked, so the marks do not
 * flicker.
 */
export function useValidation(request: WorkflowRequest | undefined) {
  const body = useSettled(request ? JSON.stringify(request) : '');
  return useQuery({
    queryKey: [...workflowKeys.all, 'validation', body],
    enabled: body !== '',
    queryFn: async () => {
      const { data, error, response } = await api.POST('/workflow-validations', {
        body: JSON.parse(body) as WorkflowRequest,
      });
      if (error) fail(error, response);
      return data;
    },
    placeholderData: keepPreviousData,
  });
}

/** Creates the workflow, or writes a new version of `workflow` from the
 * version read: a 409 when someone wrote one meanwhile. */
export function useSaveWorkflow(workflow: Workflow | undefined) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (request: WorkflowRequest) => {
      if (!workflow) {
        const { data, error, response } = await api.POST('/workflows', { body: request });
        if (error) fail(error, response);
        return data;
      }
      const { data, error, response } = await api.PATCH('/workflows/{workflowId}', {
        params: { path: { workflowId: workflow.id } },
        body: { version: workflow.version, name: request.name, definition: request.definition },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (saved) =>
      Promise.all([
        client.invalidateQueries({ queryKey: workflowKeys.channel(saved.channelId) }),
        client.invalidateQueries({ queryKey: workflowKeys.workflow(saved.id) }),
        client.invalidateQueries({ queryKey: workflowKeys.overview }),
      ]),
  });
}

/** The workflow as stored now, for a draft that met a conflict. */
export function useStoredWorkflow(workflowId: string | undefined) {
  return useQuery({
    queryKey: workflowKeys.workflow(workflowId ?? ''),
    enabled: false,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows/{workflowId}', {
        params: { path: { workflowId: workflowId ?? '' } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { type WorkflowRun, workflowKeys } from '../queries';

/** Cancels a run that has not ended, or lets a failed one go on. */
export function useRunAction(run: WorkflowRun, action: 'cancel' | 'retry') {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const path = { params: { path: { workflowRunId: run.id } } };
      const { data, error, response } =
        action === 'cancel'
          ? await api.POST('/workflow-runs/{workflowRunId}/cancel', path)
          : await api.POST('/workflow-runs/{workflowRunId}/retry', path);
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      client.setQueryData(workflowKeys.run(run.id), data);
      return client.invalidateQueries({ queryKey: workflowKeys.runs(run.workflowId) });
    },
  });
}

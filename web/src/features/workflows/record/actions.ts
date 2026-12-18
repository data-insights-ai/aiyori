// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { type Workflow, type WorkflowRun, workflowKeys } from '../queries';

// What a workflow's managers do with it and its runs. Each refreshes what
// it changed at once; other screens hear of it (workflow.changed,
// workflow_run.changed).

function useRefresh() {
  const client = useQueryClient();
  // A workspace workflow's lists are every labelled channel's.
  return (w: Pick<Workflow, 'id' | 'channelId' | 'scope'>) =>
    Promise.all([
      client.invalidateQueries({
        queryKey:
          w.scope === 'channel' && w.channelId
            ? workflowKeys.channel(w.channelId)
            : workflowKeys.channels,
      }),
      client.invalidateQueries({ queryKey: workflowKeys.workflow(w.id) }),
      client.invalidateQueries({ queryKey: workflowKeys.overview }),
      client.invalidateQueries({ queryKey: workflowKeys.runs(w.id) }),
    ]);
}

/** Turns a workflow on or off from the version the page shows; turning a
 * paused one on resumes it, and whoever does so becomes its owner. */
export function useSetEnabled(w: Workflow) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (enabled: boolean) => {
      const { data, error, response } = await api.PATCH('/workflows/{workflowId}', {
        params: { path: { workflowId: w.id } },
        body: { version: w.version, enabled },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: () => refresh(w),
  });
}

/** Resumes a workspace workflow in one channel it paused in alone, for an
 * admin; its other channels stay as they are. */
export function useResumeIn(w: Workflow) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (channelId: string) => {
      const { data, error, response } = await api.POST('/workflows/{workflowId}/resume', {
        params: { path: { workflowId: w.id } },
        body: { channelId },
      });
      if (error) fail(error, response);
      return data;
    },
    onSettled: () => refresh(w),
  });
}

/** Sets a workflow's own autonomy from the version the page shows; it
 * keeps the owner, as renaming does. */
export function useSetAutonomy(w: Workflow) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (autonomy: Workflow['autonomy']) => {
      const { data, error, response } = await api.PATCH('/workflows/{workflowId}', {
        params: { path: { workflowId: w.id } },
        body: { version: w.version, autonomy },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refresh(w),
  });
}

export function useDeleteWorkflow(w: Workflow) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/workflows/{workflowId}', {
        params: { path: { workflowId: w.id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: () => refresh(w),
  });
}

/** Starts a run of a workflow whose trigger is a command, with its input. */
export function useStartRun(w: Workflow) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (text: string) => {
      const { data, error, response } = await api.POST('/workflows/{workflowId}/runs', {
        params: { path: { workflowId: w.id } },
        // A workspace workflow starts in the channel whose list showed it.
        body: {
          ...(text ? { text } : {}),
          ...(w.scope === 'workspace' && w.channelId ? { channelId: w.channelId } : {}),
        },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => refresh(w),
  });
}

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

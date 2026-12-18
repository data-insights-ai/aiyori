// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

// workflow.changed (realtime.ts) makes a channel's list and its limits
// stale and, with its id, that workflow and its versions;
// workflow_run.changed a workflow's runs and that run.
export const workflowKeys = {
  all: ['workflows'] as const,
  kinds: ['workflows', 'kinds'] as const,
  /** Every channel's list, as a workspace workflow is on many. */
  channels: ['workflows', 'channel'] as const,
  channel: (channelId: string) => ['workflows', 'channel', channelId] as const,
  overview: ['workflows', 'overview'] as const,
  policy: ['workflows', 'policy'] as const,
  limits: (channelId: string) => ['workflows', 'limits', channelId] as const,
  workflow: (workflowId: string) => ['workflows', 'workflow', workflowId] as const,
  allRuns: ['workflows', 'runs'] as const,
  runs: (workflowId: string) => ['workflows', 'runs', workflowId] as const,
  anyRun: ['workflows', 'run'] as const,
  run: (runId: string) => ['workflows', 'run', runId] as const,
};

export type Workflow = components['schemas']['Workflow'];
export type WorkflowKind = components['schemas']['WorkflowKind'];

/** A channel's workflows, oldest first. */
export function useChannelWorkflows(channelId: string) {
  return useQuery({
    queryKey: workflowKeys.channel(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Every workspace workflow, each with the channels it paused in: one
 * page, as the workspace holds at most the policy's workflows per
 * channel of them. The admins' overview. */
export function useWorkspaceWorkflows() {
  return useQuery({
    queryKey: [...workflowKeys.overview, 'workspace'],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { scope: 'workspace' } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The workflows of every channel the admin reads, by id, a page at a
 * time: the admins' overview. */
export function useAllWorkflows() {
  return useInfiniteQuery({
    queryKey: [...workflowKeys.overview, 'channel'],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { scope: 'channel', ...(pageParam ? { cursor: pageParam } : {}) } },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (last) => last.nextCursor,
  });
}

/** The catalog of trigger and step kinds the editor builds its forms from. */
export function useWorkflowKinds() {
  return useQuery({
    queryKey: workflowKeys.kinds,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflow-kinds');
      if (error) fail(error, response);
      return data.items;
    },
    staleTime: Infinity,
  });
}

export type WorkflowRun = components['schemas']['WorkflowRun'];

/** A workflow's latest runs, the newest first: a workspace workflow's in
 * the channel whose list showed it, and in every channel the admin reads
 * where none did (the overview). Its key starts with the workflow's, so
 * workflow_run.changed refetches each. */
export function useWorkflowRuns(workflow: Pick<Workflow, 'id' | 'scope' | 'channelId'>) {
  const channelId = workflow.scope === 'workspace' ? workflow.channelId : undefined;
  return useQuery({
    queryKey: [...workflowKeys.runs(workflow.id), channelId ?? ''],
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows/{workflowId}/runs', {
        params: { path: { workflowId: workflow.id }, query: channelId ? { channelId } : {} },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One workflow run with its steps. */
export function useWorkflowRun(runId: string) {
  return useQuery({
    queryKey: workflowKeys.run(runId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflow-runs/{workflowRunId}', {
        params: { path: { workflowRunId: runId } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

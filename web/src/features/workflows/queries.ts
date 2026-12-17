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

/** The workflows of every channel the admin reads, by id, a page at a
 * time: the admins' overview. */
export function useAllWorkflows() {
  return useInfiniteQuery({
    queryKey: workflowKeys.overview,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: pageParam ? { cursor: pageParam } : {} },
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

/** A workflow's latest runs, the newest first. */
export function useWorkflowRuns(workflowId: string) {
  return useQuery({
    queryKey: workflowKeys.runs(workflowId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows/{workflowId}/runs', {
        params: { path: { workflowId } },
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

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
  /** The caller's own workflows (scope person). */
  own: ['workflows', 'own'] as const,
  /** The workflows' runs of the last hour (Limits). */
  runUse: ['workflows', 'run-use'] as const,
  policy: ['workflows', 'policy'] as const,
  /** What a channel's upkeep wrote last. */
  digests: ['workflows', 'digest'] as const,
  digest: (channelId: string) => ['workflows', 'digest', channelId] as const,
  limits: (channelId: string) => ['workflows', 'limits', channelId] as const,
  /** Every workflow read alone. */
  anyWorkflow: ['workflows', 'workflow'] as const,
  workflow: (workflowId: string) => ['workflows', 'workflow', workflowId] as const,
  /** One version of a workflow, which never changes. */
  version: (workflowId: string, version: number) =>
    ['workflows', 'version', workflowId, version] as const,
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

/** The caller's own workflows (scope person), oldest first: only they see
 * them. */
export function useOwnWorkflows() {
  return useQuery({
    queryKey: workflowKeys.own,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { scope: 'person' } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The workspace workflows, each with the channels it paused in, by id,
 * a page at a time: the admins' overview. */
export function useWorkspaceWorkflows() {
  return useOverviewPages('workspace');
}

/** The workflows of every channel the admin reads, by id, a page at a
 * time: the admins' overview. */
export function useAllWorkflows() {
  return useOverviewPages('channel');
}

/** The admins' overview of one scope, a page at a time. */
function useOverviewPages(scope: 'channel' | 'workspace') {
  return useInfiniteQuery({
    queryKey: [...workflowKeys.overview, scope],
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/workflows', {
        params: { query: { scope, ...(pageParam ? { cursor: pageParam } : {}) } },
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

/** The trigger and steps a run runs: the workflow's own while it is at
 * the run's version, else that version's, looked up in its versions a
 * page at a time; null when the reader's list does not hold it. */
export function useRunDefinition(workflow: Workflow, version: number | undefined) {
  const current = version === workflow.version;
  const stored = useQuery({
    queryKey: workflowKeys.version(workflow.id, version ?? 0),
    enabled: version !== undefined && !current,
    staleTime: Infinity,
    queryFn: async () => {
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/workflows/{workflowId}/versions', {
          params: { path: { workflowId: workflow.id }, query: cursor ? { cursor } : {} },
        });
        if (error) fail(error, response);
        const found = data.items.find((v) => v.version === version);
        if (found) return found.definition;
        cursor = data.nextCursor;
      } while (cursor);
      return null;
    },
  });
  return current ? { data: workflow.definition, isPending: false } : stored;
}

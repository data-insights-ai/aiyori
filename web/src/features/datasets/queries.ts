// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type QueryClient,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type DataSet = components['schemas']['DataSet'];
export type DataSetColumn = components['schemas']['DataSetColumn'];
export type DataSetAudience = components['schemas']['DataSetAudience'];
export type DataSetSource = components['schemas']['DataSetSource'];
export type DataSetRow = components['schemas']['DataSetRow'];
export type NewDataSet = components['schemas']['NewDataSet'];
export type DataSetChange = components['schemas']['DataSetChange'];
export type DataSetPolicy = components['schemas']['DataSetPolicy'];
export type DataSetPolicyChange = components['schemas']['DataSetPolicyChange'];

// data_set.changed on the channel's topic makes a data set's queries stale
// (realtime.ts).
export const dataSetKeys = {
  all: ['datasets'] as const,
  list: (channelId: string) => ['datasets', 'list', channelId] as const,
  one: (dataSetId: string) => ['datasets', 'one', dataSetId] as const,
  rows: (dataSetId: string) => ['datasets', 'one', dataSetId, 'rows'] as const,
  tools: ['datasets', 'tools'] as const,
  policy: ['datasets', 'policy'] as const,
};

const at = (dataSetId: string) => ({ path: { dataSetId } });

/** A conversation's data sets the reader may know of, the newest first. */
export function useDataSets(channelId: string, enabled = true) {
  return useInfiniteQuery({
    queryKey: dataSetKeys.list(channelId),
    enabled,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/channels/{channelId}/data-sets', {
        params: {
          path: { channelId },
          query: { limit: 200, ...(pageParam && { cursor: pageParam }) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

/** A data set as the reader may see it: its state says whether they get
 * its rows. */
export function useDataSet(dataSetId: string, enabled = true) {
  return useQuery({
    queryKey: dataSetKeys.one(dataSetId),
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/data-sets/{dataSetId}', {
        params: at(dataSetId),
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** A data set's rows, the last written first, a page at a time. One of the
 * setting own calls a tool with the reader's connection, so coming back to
 * the window does not read it again. */
export function useDataSetRows(dataSetId: string, enabled: boolean) {
  return useInfiniteQuery({
    queryKey: dataSetKeys.rows(dataSetId),
    enabled,
    refetchOnWindowFocus: false,
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/data-sets/{dataSetId}/rows', {
        params: {
          ...at(dataSetId),
          query: { limit: 200, ...(pageParam && { cursor: pageParam }) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

function refreshed(client: QueryClient, d: DataSet) {
  void client.invalidateQueries({ queryKey: dataSetKeys.one(d.id) });
  return client.invalidateQueries({ queryKey: dataSetKeys.list(d.channelId) });
}

export function useCreateDataSet(channelId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: NewDataSet) => {
      const { data, error, response } = await api.POST('/channels/{channelId}/data-sets', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (made) => refreshed(client, made),
  });
}

/** Changes a data set from the version read; a 409 means someone changed
 * it meanwhile, or that its rows hold the key or a column fixed. */
export function useUpdateDataSet(dataSetId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: DataSetChange) => {
      const { data, error, response } = await api.PATCH('/data-sets/{dataSetId}', {
        params: at(dataSetId),
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (now) => refreshed(client, now),
  });
}

export function useDeleteDataSet(dataSet: DataSet) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.DELETE('/data-sets/{dataSetId}', {
        params: at(dataSet.id),
      });
      if (error) fail(error, response);
    },
    onSuccess: () => client.invalidateQueries({ queryKey: dataSetKeys.list(dataSet.channelId) }),
  });
}

/** Agrees that a data set calls its tool with the reader's connection:
 * for exactly the tool and arguments they saw. */
export function useAgreeToSource(dataSetId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ tool, arguments: args }: DataSetSource) => {
      const { data, error, response } = await api.POST('/data-sets/{dataSetId}/source-agreement', {
        params: at(dataSetId),
        body: { tool, arguments: args },
      });
      if (error) fail(error, response);
      return data;
    },
    // A refusal means the tool or its arguments changed: shown anew.
    onSettled: () => client.invalidateQueries({ queryKey: dataSetKeys.one(dataSetId) }),
  });
}

/** Lets a detached workflow of the caller's fill a data set again, for
 * the readers they saw. */
export function useAgreeToReaders(dataSet: DataSet) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (workflowId: string) => {
      const { data, error, response } = await api.POST(
        '/data-sets/{dataSetId}/workflows/{workflowId}/agreement',
        {
          params: { path: { dataSetId: dataSet.id, workflowId } },
          body: { version: dataSet.version },
        },
      );
      if (error) fail(error, response);
      return data;
    },
    onSettled: () => refreshed(client, dataSet),
  });
}

/** The reading tools a data set of the setting own can call; an admin's
 * list has those not released too. */
export function useDataSetTools(enabled = true) {
  return useQuery({
    queryKey: dataSetKeys.tools,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/data-set-tools');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** The workspace's policy for data sets with the operator's ceilings;
 * admins alone read it. */
export function useDataSetPolicy() {
  return useQuery({
    queryKey: dataSetKeys.policy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/data-set-policy');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the policy from the version read; a 409 means another admin
 * changed it meanwhile. */
export function useSetDataSetPolicy() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (body: DataSetPolicyChange) => {
      const { data, error, response } = await api.PUT('/data-set-policy', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (data) => {
      client.setQueryData(dataSetKeys.policy, data);
      return client.invalidateQueries({ queryKey: dataSetKeys.tools });
    },
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { integrationKeys, useRefetchingMutation } from '../integrations';
import { leaveFor } from '../../ui/navigation/leave';

// Under the integrations' keys, so a resync after a reconnect refetches
// them with those; the feature's realtime.ts makes them stale.
export const meetingKeys = {
  apps: [...integrationKeys.all, 'meeting-apps'] as const,
  feeds: (channelId: string) => [...integrationKeys.all, 'meeting-feeds', channelId] as const,
  imports: (feedId: string) => [...integrationKeys.all, 'meeting-imports', feedId] as const,
};

export type MeetingApp = components['schemas']['MeetingApp'];
export type MeetingAppRequest = components['schemas']['MeetingAppRequest'];
export type MeetingFeed = components['schemas']['MeetingFeed'];
export type MeetingFeedSettings = components['schemas']['MeetingFeedSettings'];
export type MeetingImport = components['schemas']['MeetingImport'];
export type MeetingTool = components['schemas']['MeetingToolName'];
/** A meeting tool whose transcripts come into channels, set up here. */
export type MeetingAppTool = components['schemas']['MeetingAppTool'];

/** The meeting tools whose apps an admin sets up here (Zoom); Google's
 * OAuth client is the connectors feature's. */
export const appTools: readonly MeetingAppTool[] = ['zoom'];

/** The meeting tools where people create video calls (/meet). */
export const callTools: readonly MeetingTool[] = ['google'];

/** How many imports a page of a feed's log holds. */
const importPage = 10;

export function useMeetingApps() {
  return useQuery({
    queryKey: meetingKeys.apps,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/meeting-apps');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

function useAppMutation<T>(run: (input: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: meetingKeys.apps }),
  });
}

export function useSetMeetingApp() {
  return useAppMutation(
    async ({ tool, body }: { tool: MeetingAppTool; body: MeetingAppRequest }) => {
      const { data, error, response } = await api.PUT('/meeting-apps/{tool}', {
        params: { path: { tool } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useDeleteMeetingApp() {
  return useAppMutation(async (tool: MeetingAppTool) => {
    const { error, response } = await api.DELETE('/meeting-apps/{tool}', {
      params: { path: { tool } },
    });
    if (error) fail(error, response);
  });
}

export function useMeetingFeeds(channelId: string) {
  return useQuery({
    queryKey: meetingKeys.feeds(channelId),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/meeting-feeds', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

export function useStartMeetingSignIn() {
  return useMutation({
    mutationFn: async (
      body: MeetingFeedSettings & { channelId: string; tool: MeetingTool },
    ): Promise<void> => {
      const { data, error, response } = await api.POST('/meeting-feeds/sign-in', { body });
      if (error) fail(error, response);
      leaveFor(data.url);
    },
  });
}

/** Finishes connecting with what the meeting tool sent back. */
export function useFinishMeetingSignIn() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: { state: string; code?: string; iss?: string; error?: string }) => {
      const { data, error, response } = await api.POST('/meeting-feeds/sign-in/finish', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (feed) =>
      queryClient.invalidateQueries({ queryKey: meetingKeys.feeds(feed.channelId) }),
  });
}

/** A change to a channel's meeting feeds; the list refetches. */
function useFeedMutation<T, R>(channelId: string, run: (input: T) => Promise<R>) {
  return useRefetchingMutation(meetingKeys.feeds(channelId), run);
}

export function useUpdateMeetingFeed(channelId: string) {
  return useFeedMutation(
    channelId,
    async ({ feedId, settings }: { feedId: string; settings: MeetingFeedSettings }) => {
      const { data, error, response } = await api.PUT('/meeting-feeds/{feedId}', {
        params: { path: { feedId } },
        body: settings,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useDeleteMeetingFeed(channelId: string) {
  return useFeedMutation(channelId, async (feedId: string) => {
    const { error, response } = await api.DELETE('/meeting-feeds/{feedId}', {
      params: { path: { feedId } },
    });
    if (error) fail(error, response);
  });
}

/** A feed's imports, newest first, by pages. */
export function useMeetingImports(feedId: string) {
  return useInfiniteQuery({
    queryKey: meetingKeys.imports(feedId),
    initialPageParam: undefined as string | undefined,
    queryFn: async ({ pageParam }) => {
      const { data, error, response } = await api.GET('/meeting-feeds/{feedId}/imports', {
        params: {
          path: { feedId },
          query: { limit: importPage, ...(pageParam === undefined ? {} : { cursor: pageParam }) },
        },
      });
      if (error) fail(error, response);
      return data;
    },
    getNextPageParam: (page) => page.nextCursor,
  });
}

export function useImportMeeting(feedId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (meetingId: string) => {
      const { data, error, response } = await api.POST('/meeting-feeds/{feedId}/imports', {
        params: { path: { feedId } },
        body: { meetingId },
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: meetingKeys.imports(feedId) }),
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';

export type Notification = components['schemas']['Notification'];
export type NotificationSettings = components['schemas']['NotificationSettings'];
export type SettingsUpdate = components['schemas']['NotificationSettingsUpdate'];
export type Level = components['schemas']['NotificationLevel'];
export type Inbox = components['schemas']['Inbox'];
export type ChannelSettingsUpdate = components['schemas']['ChannelNotificationSettingsUpdate'];

// Realtime events (the feature's realtime.ts) invalidate these keys; nothing polls.
export const notifyKeys = {
  all: ['notify'] as const,
  list: ['notify', 'notifications'] as const,
  inbox: ['notify', 'inbox'] as const,
  settings: ['notify', 'settings'] as const,
  // Under settings, so notification-settings.changed refetches them too.
  subscriptions: ['notify', 'settings', 'subscriptions'] as const,
  delivery: ['notify', 'delivery'] as const,
};

/** The newest notifications and how many are unread. */
export function useNotifications() {
  return useQuery({
    queryKey: notifyKeys.list,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/notifications', {
        params: { query: { limit: 50 } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useInbox() {
  return useQuery({
    queryKey: notifyKeys.inbox,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/inbox');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useNotificationSettings() {
  return useQuery({
    queryKey: notifyKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/me/notification-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Settings changes all answer with the settings as stored. */
export function useSettingsMutation<T>(call: (input: T) => Promise<NotificationSettings>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: call,
    onSuccess: (settings) => {
      queryClient.setQueryData(notifyKeys.settings, settings);
    },
  });
}

export function useUpdateSettings() {
  return useSettingsMutation(async (body: SettingsUpdate) => {
    const { data, error, response } = await api.PUT('/me/notification-settings', { body });
    if (error) fail(error, response);
    return data;
  });
}

/** Turns do not disturb on for minutes, or ends it with null. */
export function useDoNotDisturb() {
  return useSettingsMutation(async (minutes: number | null) => {
    const { data, error, response } =
      minutes === null
        ? await api.DELETE('/me/do-not-disturb')
        : await api.PUT('/me/do-not-disturb', { body: { minutes } });
    if (error) fail(error, response);
    return data;
  });
}

/** Appears offline to everyone else, or shows one's presence again. */
export function useAppearOffline() {
  return useSettingsMutation(async (on: boolean) => {
    const { data, error, response } = on
      ? await api.PUT('/me/appear-offline')
      : await api.DELETE('/me/appear-offline');
    if (error) fail(error, response);
    return data;
  });
}

export function useChannelSettings(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: ChannelSettingsUpdate) => {
      const { error, response } = await api.PUT('/channels/{channelId}/notification-settings', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: notifyKeys.all }),
  });
}

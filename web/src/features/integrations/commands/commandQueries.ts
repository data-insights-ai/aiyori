// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryKey, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { chatKeys, plainOnly } from '../../chat';
import { integrationKeys } from '..';

export type Command = components['schemas']['Command'];
export type CommandRun = components['schemas']['CommandRun'];

/** The commands the caller may use in a channel, for the composer's menu. */
export function useCommands(channelId: string) {
  const guest = useIsGuest();
  return useQuery({
    queryKey: integrationKeys.commands(channelId),
    enabled: !guest,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/channels/{channelId}/commands', {
        params: { path: { channelId } },
      });
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** Runs a command; a public answer arrives as a message, so the channel
 * and the thread refetch. */
export function useRunCommand(channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: CommandRun) => {
      // The server reads the arguments: only in a plain channel.
      await plainOnly(queryClient, channelId);
      const { data, error, response } = await api.POST('/channels/{channelId}/commands', {
        params: { path: { channelId } },
        body,
      });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: (result, run) => {
      if (result.visibility !== 'public') return;
      const keys: QueryKey[] = [chatKeys.messages(channelId), chatKeys.channel(channelId)];
      if (run.threadRootId !== undefined)
        keys.push(chatKeys.replies(run.threadRootId), chatKeys.message(run.threadRootId));
      return Promise.all(keys.map((queryKey) => queryClient.invalidateQueries({ queryKey })));
    },
  });
}

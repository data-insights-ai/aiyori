// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryKey, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { chatKeys, plainOnly } from '../../chat';
import { integrationKeys, useDeliveryLog } from '..';

export type Command = components['schemas']['Command'];
export type CommandRun = components['schemas']['CommandRun'];
export type SlashCommand = components['schemas']['SlashCommand'];
export type SlashCommandRequest = components['schemas']['SlashCommandRequest'];
export type SlashCommandChange = components['schemas']['SlashCommandChange'];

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

export function useSlashCommands() {
  return useQuery({
    queryKey: integrationKeys.slashCommands,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/slash-commands');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** A registered command's calls. */
export function useSlashCommandDeliveries(commandId: string) {
  return useDeliveryLog(integrationKeys.commandDeliveries(commandId), async (query) => {
    const { data, error, response } = await api.GET('/slash-commands/{commandId}/deliveries', {
      params: { path: { commandId }, query },
    });
    if (error) fail(error, response);
    return data;
  });
}

/** A change to the registered commands; they and every menu refetch. */
function useCommandMutation<T, R>(run: (input: T) => Promise<R>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSuccess: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: integrationKeys.slashCommands }),
        queryClient.invalidateQueries({ queryKey: integrationKeys.allCommands }),
      ]),
  });
}

export function useCreateSlashCommand() {
  return useCommandMutation(async (body: SlashCommandRequest) => {
    const { data, error, response } = await api.POST('/slash-commands', { body });
    if (error) fail(error, response);
    return data;
  });
}

export function useUpdateSlashCommand() {
  return useCommandMutation(
    async ({ commandId, change }: { commandId: string; change: SlashCommandChange }) => {
      const { data, error, response } = await api.PATCH('/slash-commands/{commandId}', {
        params: { path: { commandId } },
        body: change,
      });
      if (error) fail(error, response);
      return data;
    },
  );
}

export function useRotateSlashCommand() {
  return useCommandMutation(async (commandId: string) => {
    const { data, error, response } = await api.POST('/slash-commands/{commandId}/secret', {
      params: { path: { commandId } },
    });
    if (error) fail(error, response);
    return data;
  });
}

export function useDeleteSlashCommand() {
  return useCommandMutation(async (commandId: string) => {
    const { error, response } = await api.DELETE('/slash-commands/{commandId}', {
      params: { path: { commandId } },
    });
    if (error) fail(error, response);
  });
}

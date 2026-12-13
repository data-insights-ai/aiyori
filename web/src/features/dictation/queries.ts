// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { integrationKeys } from '../integrations';

// Under the integrations' keys, so a resync after a reconnect refetches
// them with those. dictation.changed (realtime.ts) makes them stale.
export const dictationKeys = {
  settings: [...integrationKeys.all, 'dictation-settings'] as const,
};

export type DictationSettings = components['schemas']['DictationSettings'];
export type DictationSettingsChange = components['schemas']['DictationSettingsChange'];
export type DictationMode = components['schemas']['DictationMode'];

/** How dictation works: off, the browser's recognition or the service. */
export function useDictationSettings() {
  return useQuery({
    queryKey: dictationKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/dictation-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useUpdateDictationSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: DictationSettingsChange) => {
      const { data, error, response } = await api.PATCH('/dictation-settings', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: dictationKeys.settings }),
  });
}

/** Sends a recording to the server, which has the workspace's
 * speech-to-text service write it down; the browser never calls the
 * service. */
export async function transcribe(audio: Blob, language: string): Promise<string> {
  const { data, error, response } = await api.POST('/transcriptions', {
    params: { query: { language } },
    body: audio as unknown as string,
    bodySerializer: (body) => body,
    headers: { 'Content-Type': 'application/octet-stream' },
  });
  if (error) fail(error, response);
  return data.text;
}

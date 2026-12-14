// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { integrationKeys } from '../integrations';

// Under the integrations' keys, as dictation's, so a resync after a
// reconnect refetches them with those. scanning.changed (realtime.ts)
// makes them stale.
export const scanningKeys = {
  settings: [...integrationKeys.all, 'scanning-settings'] as const,
};

export type ScanningSettings = components['schemas']['ScanningSettings'];
export type ScanningSettingsChange = components['schemas']['ScanningSettingsChange'];
export type ScanningMode = components['schemas']['ScanningMode'];
export type ScanningOverLimit = components['schemas']['ScanningOverLimit'];
export type ScanningUnreachable = components['schemas']['ScanningUnreachable'];

/** Whether and how uploads are scanned for malware. */
export function useScanningSettings() {
  return useQuery({
    queryKey: scanningKeys.settings,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/scanning-settings');
      if (error) fail(error, response);
      return data;
    },
  });
}

export function useUpdateScanningSettings() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: ScanningSettingsChange) => {
      const { data, error, response } = await api.PATCH('/scanning-settings', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: scanningKeys.settings }),
  });
}

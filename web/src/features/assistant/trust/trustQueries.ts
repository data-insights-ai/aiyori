// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { assistantKeys } from '..';

export type TrustPolicy = components['schemas']['AssistantTrustPolicy'];
export type TrustLevel = components['schemas']['AssistantTrustLevel'];
export type ConfirmationAsk = components['schemas']['AssistantConfirmationAsk'];
export type Always = NonNullable<
  components['schemas']['AssistantConfirmationAcceptance']['always']
>;

/** The tool groups the organization's caps name, in the order shown. */
export const trustGroups = [
  'mail',
  'calendar',
  'drive',
  'documents',
  'web',
  'browser',
  'sandbox',
  'connectors',
  'skills',
] as const;

/** The organization's caps on always-allow rules; everyone reads them. */
export function useTrustPolicy() {
  return useQuery({
    queryKey: assistantKeys.trustPolicy,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-trust-policy');
      if (error) fail(error, response);
      return data;
    },
  });
}

/** Replaces the caps; admins alone. */
export function useSetTrustPolicy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (body: TrustPolicy) => {
      const { data, error, response } = await api.PUT('/assistant-trust-policy', { body });
      if (error) fail(error, response);
      return data;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: assistantKeys.trustPolicy }),
  });
}

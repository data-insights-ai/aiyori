// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import { assistantKeys } from '..';
import '../assistant.css';

export function useOrganizationInstructions() {
  return useQuery({
    queryKey: assistantKeys.instructions,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/assistant-instructions');
      if (error) fail(error, response);
      return data.instructions;
    },
  });
}

export function useSetOrganizationInstructions() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (instructions: string) => {
      const { data, error, response } = await api.PUT('/assistant-instructions', {
        body: { instructions },
      });
      if (error) fail(error, response);
      return data.instructions;
    },
    onSuccess: (instructions) => {
      queryClient.setQueryData(assistantKeys.instructions, instructions);
    },
  });
}

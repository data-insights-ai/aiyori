// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { scheduleKeys } from '../queries';

export type MessageProposal = components['schemas']['MessageProposal'];

/** The messages the person's service accounts (their AI tools) propose,
 * waiting for them, every page of them, so the page counts all that
 * wait; message-proposals.changed refetches them. An account keeps at
 * most 20 waiting and a person at most 25 accounts: a few pages at most. */
export function useMessageProposals() {
  return useQuery({
    queryKey: scheduleKeys.proposals,
    queryFn: async () => {
      const all: MessageProposal[] = [];
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/message-proposals', {
          params: { query: { limit: 200, ...(cursor === undefined ? {} : { cursor }) } },
        });
        if (error) fail(error, response);
        all.push(...data.items);
        cursor = data.nextCursor;
      } while (cursor !== undefined);
      return all;
    },
  });
}

function useProposalMutation<T>(run: (input: T) => Promise<unknown>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSettled: () => queryClient.invalidateQueries({ queryKey: scheduleKeys.proposals }),
  });
}

/** Sends a proposal as the account that made it, with the person's edit
 * when they changed the text. */
export function useSendProposal() {
  return useProposalMutation(async ({ id, markdown }: { id: string; markdown?: string }) => {
    const { data, error, response } = await api.POST(
      '/message-proposals/{messageProposalId}/send',
      {
        params: { path: { messageProposalId: id } },
        body: markdown === undefined ? {} : { markdown },
      },
    );
    if (error) fail(error, response);
    return data;
  });
}

/** Discards a proposal; nothing is posted. */
export function useDiscardProposal() {
  return useProposalMutation(async (id: string) => {
    const { error, response } = await api.DELETE('/message-proposals/{messageProposalId}', {
      params: { path: { messageProposalId: id } },
    });
    if (error) fail(error, response);
  });
}

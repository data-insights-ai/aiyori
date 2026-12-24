// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../api/client';
import { fail, ProblemError } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';

export type Proposal = components['schemas']['Proposal'];
export type ProposalKind = components['schemas']['ProposalKind'];
type Problem = components['schemas']['ProposalRefusedProblem'];

/** What waits for the person; proposals.changed makes it stale. */
export const waitingKeys = {
  all: ['notify', 'proposals'] as const,
  list: (kind?: ProposalKind) => ['notify', 'proposals', 'list', kind ?? 'all'] as const,
  one: (id: string) => ['notify', 'proposals', 'one', id] as const,
};

/** Every proposal that waits for the person, oldest first, of one kind
 * or all: every page, so Activity counts all that wait. A person has
 * few at once (an agent keeps at most 20 messages waiting). */
export function useProposals(kind?: ProposalKind, enabled = true) {
  return useQuery({
    queryKey: waitingKeys.list(kind),
    enabled,
    // No event tells the members of a large conversation what waits there
    // for whoever posts, so each screen that shows it asks anew.
    staleTime: 0,
    queryFn: async () => {
      const all: Proposal[] = [];
      let cursor: string | undefined;
      do {
        const { data, error, response } = await api.GET('/proposals', {
          params: {
            query: {
              limit: 200,
              ...(kind ? { kind } : {}),
              ...(cursor === undefined ? {} : { cursor }),
            },
          },
        });
        if (error) fail(error, response);
        all.push(...data.items);
        cursor = data.nextCursor;
      } while (cursor !== undefined);
      return all;
    },
  });
}

/** One proposal with everything to decide it (a skill's files). */
export function useProposal(id: string) {
  return useQuery({
    queryKey: waitingKeys.one(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/proposals/{proposalId}', {
        params: { path: { proposalId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** A refusal of the kind's edits: why and where (a skill's file). */
export class ProposalRefused extends ProblemError {
  constructor(readonly problem: Problem) {
    super(422, problem.title, undefined, problem.type);
  }
}

/** Accepts a proposal, as proposed or with the kind's edits, and gives
 * what the acceptance made, in the kind's own form; a refusal of the
 * edits throws ProposalRefused. A feature that maps either to its own
 * form calls it in its own mutation. */
export async function acceptProposal(id: string, edits?: object) {
  const { data, error, response } = await api.POST('/proposals/{proposalId}/acceptance', {
    params: { path: { proposalId: id } },
    body: edits === undefined ? {} : { edits: edits as Record<string, unknown> },
  });
  if (error) {
    if (response.status === 422) throw new ProposalRefused(error);
    fail(error, response);
  }
  return data;
}

/** Rejects a proposal; nothing of it takes effect. */
export async function rejectProposal(id: string) {
  const { error, response } = await api.POST('/proposals/{proposalId}/rejection', {
    params: { path: { proposalId: id } },
  });
  if (error) fail(error, response);
}

/** A decision's mutation: run, then Waiting for you refetches. */
export function useDecision<T, R>(run: (input: T) => Promise<R>) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: run,
    onSettled: () => queryClient.invalidateQueries({ queryKey: waitingKeys.all }),
  });
}

export function useAcceptProposal() {
  return useDecision(({ id, edits }: { id: string; edits?: object }) => acceptProposal(id, edits));
}

export function useRejectProposal() {
  return useDecision(rejectProposal);
}

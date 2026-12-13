// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../../../api/client';
import { fail } from '../../../../api/problem';
import type { components } from '../../../../api/schema.gen';
import { skillProposalKeys } from '../..';
import { refusedOr } from '..';

export type SkillProposal = components['schemas']['SkillProposal'];
export type ProposalDetails = components['schemas']['SkillProposalDetails'];
export type ProposalFile = components['schemas']['SkillProposalFile'];
type SkillFile = components['schemas']['SkillFile'];

/** The proposals that wait for the caller, newest first. */
export function useSkillProposals() {
  return useQuery({
    queryKey: skillProposalKeys.list,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/skill-proposals');
      if (error) fail(error, response);
      return data.items;
    },
  });
}

/** One proposal with every file on both sides, fetched once it is open. */
export function useSkillProposal(id: string) {
  return useQuery({
    queryKey: skillProposalKeys.one(id),
    queryFn: async () => {
      const { data, error, response } = await api.GET('/skill-proposals/{proposalId}', {
        params: { path: { proposalId: id } },
      });
      if (error) fail(error, response);
      return data;
    },
  });
}

/** After a decision the proposals refetch; the skill it wrote arrives as
 * skill.updated, which the server sends with the write. */
function useRefresh() {
  const queryClient = useQueryClient();
  return () => queryClient.invalidateQueries({ queryKey: skillProposalKeys.all });
}

/** Accepts as proposed, or with the files as the person edited them. */
export function useAcceptSkillProposal(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (body: { skillDigest?: string; files?: SkillFile[] }) => {
      const { data, error, response } = await api.POST('/skill-proposals/{proposalId}/acceptance', {
        params: { path: { proposalId: id } },
        body,
      });
      if (error) refusedOr(error, response);
      return data;
    },
    onSuccess: refresh,
  });
}

export function useRejectSkillProposal(id: string) {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async () => {
      const { error, response } = await api.POST('/skill-proposals/{proposalId}/rejection', {
        params: { path: { proposalId: id } },
      });
      if (error) fail(error, response);
    },
    onSuccess: refresh,
  });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../../api/schema.gen';
import {
  acceptProposal,
  ProposalRefused,
  rejectProposal,
  useDecision,
  useProposal,
} from '../../../notify';
import { SkillRefused } from '..';

export type SkillProposal = components['schemas']['SkillProposal'];
export type ProposalDetails = components['schemas']['SkillProposalDetails'];
export type ProposalFile = components['schemas']['SkillProposalFile'];
type SkillFile = components['schemas']['SkillFile'];
type SkillDetails = components['schemas']['SkillDetails'];
type SkillProblemReason = components['schemas']['SkillProblemReason'];

/** One proposal with every file on both sides, fetched once it is open. */
export function useSkillProposal(id: string) {
  const q = useProposal(id);
  return { ...q, data: q.data?.details as ProposalDetails | undefined };
}

/** Accepts as proposed, or with the files as the person edited them; the
 * skill it wrote arrives as skill.updated, which the server sends with
 * the write. A refusal names the file, as an upload's does. */
export function useAcceptSkillProposal(id: string) {
  return useDecision(async (edits: { skillDigest?: string; files?: SkillFile[] }) => {
    try {
      return (await acceptProposal(id, edits)).details as unknown as SkillDetails;
    } catch (e) {
      if (e instanceof ProposalRefused)
        throw new SkillRefused(e.problem.reason as SkillProblemReason, e.problem.where);
      throw e;
    }
  });
}

export function useRejectSkillProposal(id: string) {
  return useDecision(() => rejectProposal(id));
}

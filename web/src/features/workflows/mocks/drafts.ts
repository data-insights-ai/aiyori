// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';

type Workflow = components['schemas']['Workflow'];
type Proposal = components['schemas']['WorkflowProposal'];

// Workflows proposed to a person, as the server keeps them: theirs alone,
// off, and no workflow until they enable it.

/** How many wait for one person at most. */
export const maxDraftsMock = 20;

const days = (from: string, n: number) =>
  new Date(Date.parse(from) + n * 24 * 60 * 60 * 1000).toISOString();

/** `w` as proposed to the person who owns it, by `proposedBy`. */
export function asDraftMock(
  w: Workflow,
  proposedBy: string,
  foreignInput: Proposal['foreignInput'] = [],
): Workflow {
  return {
    ...w,
    enabled: false,
    version: 1,
    proposal: {
      proposedBy,
      proposedAt: w.createdAt,
      expiresAt: days(w.createdAt, 30),
      foreignInput,
    },
  };
}

/** Whether the caller reads a workflow: another person's draft is none. */
export const visibleMock = (w: Workflow) => !w.proposal || w.ownerId === me();

/** A draft changed counts its version up; enabled, it is the person's
 * workflow at version 1. */
export function changedDraftMock(draft: Workflow, next: Workflow): Workflow {
  const { proposal, ...rest } = next;
  if (next.enabled) return { ...rest, version: 1 };
  return { ...rest, ...(proposal ? { proposal } : {}), version: draft.version + 1 };
}

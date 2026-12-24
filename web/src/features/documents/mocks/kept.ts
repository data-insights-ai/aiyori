// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Step } from '@tiptap/pm/transform';

import type { components } from '../../../api/schema.gen';

export type KeptVersion = components['schemas']['DocumentVersion'] & {
  content: Record<string, unknown>;
};

export interface KeptComment {
  messageId: string;
  by: string;
  createdAt: string;
  from: number;
  to: number;
}

/** An edit of automation: the block its range holds, `before`, becomes a
 * paragraph `after`; without `before` it is written at `from`. */
export interface KeptEdit {
  id: string;
  suggested: boolean;
  by: string;
  for: string;
  acceptedBy?: string;
  createdAt: string;
  foreignInput?: components['schemas']['DocumentForeignInputs'] | undefined;
  before?: string;
  after: string;
  /** The text above an insertion. */
  below?: string | undefined;
  from: number;
  to: number;
}

/** Moves the comments and edits over a commit's steps, by the server's rule. */
export function movePlaces(
  k: { comments: KeptComment[]; edits?: KeptEdit[] },
  steps: readonly { step: Step }[],
) {
  for (const c of [...k.comments, ...(k.edits ?? [])])
    for (const { step } of steps) {
      const map = step.getMap();
      const gone = c.from >= c.to;
      c.from = map.map(c.from, 1);
      c.to = gone ? c.from : Math.max(c.from, map.map(c.to, -1));
    }
}

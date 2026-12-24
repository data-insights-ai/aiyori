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

/** Moves the comments over a commit's steps, by the server's rule. */
export function moveComments(k: { comments: KeptComment[] }, steps: readonly { step: Step }[]) {
  for (const c of k.comments)
    for (const { step } of steps) {
      const map = step.getMap();
      const gone = c.from >= c.to;
      c.from = map.map(c.from, 1);
      c.to = gone ? c.from : Math.max(c.from, map.map(c.to, -1));
    }
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createContext, useContext } from 'react';

import type { Workflow, WorkflowKind } from '../queries';
import type { Field } from './catalog';
import type { Definition, Path, Reference } from './draft';

/** Whose a workflow is, a channel's with its channel, and its id. */
export interface Home {
  scope: Workflow['scope'];
  channelId?: string;
  workflowId?: string;
}

/** What every card and field of the editor reads: the catalog, the
 * draft and how to change it, and validateWorkflow's problems. */
export interface Editing {
  kinds: readonly WorkflowKind[];
  definition: Definition;
  change: (update: (def: Definition) => Definition) => void;
  /** The problems at a pointer (/definition/steps/0/text), and below it
   * when `below`. */
  problemsAt: (pointer: string, below?: boolean) => string[];
  /** The step kinds the policy allows; undefined for every kind. */
  stepKinds: readonly string[] | undefined;
  /** The most branches of a parallel step the policy allows; undefined
   * until validateWorkflow said. */
  maxBranches: number | undefined;
  /** Says a change away from the focus, such as a moved step. */
  announce: (text: string) => void;
  /** A workspace workflow's: its steps act in each run's channel, and
   * no other place may be named. */
  workspace: boolean;
  /** A person's own workflow's: it has no channel, so every place is
   * named. */
  personal: boolean;
  /** The channel the workflow is of; undefined for the others. */
  channelId: string | undefined;
  /** Where the workflow is, which says what it may start, and its id once
   * it is stored. */
  home: Home;
}

/** What a field's control gets: its value, how to change it, its texts
 * and the values of the trigger and earlier steps it may name. */
export interface FieldProps {
  id: string;
  field: Field;
  /** Where the field is in the definition, for one read with another. */
  path: Path;
  value: unknown;
  set: (value: unknown) => void;
  text: { label: string; hint: string; hintTone: 'neutral' | 'error' };
  references: Reference[];
}

export const EditingContext = createContext<Editing | null>(null);

export function useEditing(): Editing {
  const editing = useContext(EditingContext);
  if (!editing) throw new Error('useEditing outside the workflow editor');
  return editing;
}

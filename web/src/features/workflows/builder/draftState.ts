// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';

import { useKeptState } from '../../../ui/keptState';
import {
  type Definition,
  type Editing,
  type WorkflowRequest,
  changesDefinition,
  useProblemText,
  useValidation,
} from '../editor';
import { type Workflow, type WorkflowKind, useWorkflowKinds } from '../queries';

// A workflow's draft in the builder: changes stay a draft until "Save
// version" (ADR 0037, "Authoring"). It is kept beyond the page, which
// the phone and desk layouts mount anew as a window resizes or a phone
// turns, and when the person leaves and comes back.

/** A draft as it is kept: the version it was read from, its name, a
 * workspace workflow's label, and its definition once changed. */
interface Kept {
  base: Workflow | undefined;
  name: string;
  edited: Definition | undefined;
  labelId: string;
}

/** A draft as it starts: from the version read, or empty. */
const keptOf = (w: Workflow | undefined): Kept => ({
  base: w,
  name: w?.name ?? '',
  edited: undefined,
  labelId: w?.labelId ?? '',
});

const firstDraft = (kinds: readonly WorkflowKind[]): Definition => ({
  trigger: { kind: kinds.find((k) => k.role === 'trigger')?.kind ?? 'command' },
  steps: [],
});

/** What validateWorkflow and saving get. Without a channel the workflow
 * is the workspace's: its place is a label, which the server asks for
 * (problem label) until one is chosen. */
function requestOf(
  channelId: string | undefined,
  labelId: string,
  name: string,
  definition: Definition,
): WorkflowRequest {
  if (channelId !== undefined) return { scope: 'channel', channelId, name, definition };
  return { scope: 'workspace', ...(labelId ? { labelId } : {}), name, definition };
}

const draftKey = (channelId: string | undefined, w: Workflow | undefined) =>
  `workflows.draft.${w?.id ?? `new.${channelId ?? 'workspace'}`}`;

/** The draft and what goes with it: its name and definition, the version
 * it was read from (a conflict's reload replaces it), validateWorkflow's
 * answer and what the forms read (`editing`, once the catalog is there).
 * `changed` says it differs from the version read. */
export function useDraft(channelId: string | undefined, workflow: Workflow | undefined) {
  const kinds = useWorkflowKinds();
  const [kept, keep] = useKeptState<Kept>(draftKey(channelId, workflow));
  const held: Kept = kept ?? keptOf(workflow);
  const { base, name, labelId } = held;
  const [said, setSaid] = useState('');
  const definition = held.edited ?? base?.definition ?? (kinds.data && firstDraft(kinds.data));
  const workspace = channelId === undefined;
  const request = definition && requestOf(channelId, labelId, name, definition);
  const validation = useValidation(request);
  const problemText = useProblemText();
  const problems = validation.data?.problems;
  const editing: Editing | undefined = kinds.data &&
    definition && {
      kinds: kinds.data,
      definition,
      change: (update) => {
        keep({ ...held, edited: update(definition) });
      },
      problemsAt: (at, below = false) =>
        (problems ?? [])
          .filter((p) => p.path === at || (below && p.path.startsWith(`${at}/`)))
          .map(problemText),
      stepKinds: validation.data?.allowed.stepKinds,
      maxBranches: validation.data?.allowed.limits.branchesPerParallel,
      announce: setSaid,
      workspace,
    };
  const changed =
    base === undefined ||
    name !== base.name ||
    (definition !== undefined && changesDefinition(base, definition));
  return {
    kinds,
    base,
    name,
    setName: (next: string) => {
      keep({ ...held, name: next });
    },
    labelId,
    setLabel: (next: string) => {
      keep({ ...held, labelId: next });
    },
    workspace,
    request,
    validation,
    editing,
    changed,
    said,
    /** Starts the draft anew from a version: one saved or reloaded. */
    restart: (w: Workflow) => {
      keep(keptOf(w));
    },
    forget: () => {
      keep(undefined);
    },
  };
}

export type Draft = ReturnType<typeof useDraft>;

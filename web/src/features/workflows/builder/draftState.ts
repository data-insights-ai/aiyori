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
// version" (docs/explanation/workflows.md, "Authoring"). It is kept beyond the page, which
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

/** Whose a draft is: a channel's, the caller's own (person), or the
 * workspace's, whose place is a label, which the server asks for (problem
 * label) until one is chosen. */
type Whose =
  | { scope: 'channel'; channelId: string }
  | { scope: 'person' }
  | { scope: 'workspace'; labelId: string };

const whoseOf = (channelId: string | undefined, personal: boolean, labelId: string): Whose =>
  personal
    ? { scope: 'person' }
    : channelId === undefined
      ? { scope: 'workspace', labelId }
      : { scope: 'channel', channelId };

/** What validateWorkflow and saving get. */
function requestOf(whose: Whose, name: string, definition: Definition): WorkflowRequest {
  if (whose.scope === 'workspace') {
    const { labelId } = whose;
    return { scope: 'workspace', ...(labelId ? { labelId } : {}), name, definition };
  }
  return { ...whose, name, definition };
}

// Where a new draft is kept apart from the others.
const placeOf = (channelId: string | undefined, personal: boolean) =>
  personal ? 'own' : (channelId ?? 'workspace');

const draftKey = (place: string, w: Workflow | undefined) =>
  `workflows.draft.${w?.id ?? `new.${place}`}`;

/** The draft and what goes with it: its name and definition, the version
 * it was read from (a conflict's reload replaces it), validateWorkflow's
 * answer and what the forms read (`editing`, once the catalog is there).
 * `changed` says it differs from the version read. */
export function useDraft(
  channelId: string | undefined,
  workflow: Workflow | undefined,
  personal: boolean,
) {
  const kinds = useWorkflowKinds();
  const [kept, keep] = useKeptState<Kept>(draftKey(placeOf(channelId, personal), workflow));
  const held: Kept = kept ?? keptOf(workflow);
  const { base, name, labelId } = held;
  const [said, setSaid] = useState('');
  const definition = held.edited ?? base?.definition ?? (kinds.data && firstDraft(kinds.data));
  const whose = whoseOf(channelId, personal, labelId);
  const workspace = whose.scope === 'workspace';
  const request = definition && requestOf(whose, name, definition);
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
      personal,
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
    personal,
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

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';

import { readKept, useKeptState, writeKept } from '../../../ui/keptState';
import {
  type Definition,
  type Editing,
  type WorkflowRequest,
  changesDefinition,
  useProblemText,
  useValidation,
} from '../editor';
import { type Workflow, type WorkflowKind, useWorkflowKinds } from '../queries';
import type { WorkflowFile } from '../file';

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
  /** How many files were read into it: each starts its forms anew. */
  files?: number;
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

/** After `sent` was saved as `saved`: the draft at `key` is done with, and
 * the page shows the saved version. What the person changed while the save
 * ran stays a draft, now of the saved version, where its builder looks for
 * it (a new workflow gets an address of its own). It runs with the save,
 * whether or not the builder is still there. */
function settle(key: string, place: string, sent: WorkflowRequest, saved: Workflow): void {
  const now = readKept(key) as Kept | undefined;
  writeKept(key, undefined);
  if (!now) return;
  const definition = now.edited ?? now.base?.definition;
  if (now.name === sent.name && JSON.stringify(definition) === JSON.stringify(sent.definition))
    return;
  writeKept(draftKey(place, saved), { ...now, base: saved, labelId: saved.labelId ?? '' });
}

/** What the forms say is wrong. A new workflow is empty before anyone did
 * anything: what it lacks is no mistake yet. */
const problemsOf = <P>({ base }: Kept, touched: boolean, found: P[] = []): P[] =>
  touched || base ? found : [];

/** Whether the draft differs from the version it was read from. */
const differs = ({ base, name }: Kept, definition: Definition | undefined) =>
  base === undefined ||
  name !== base.name ||
  (definition !== undefined && changesDefinition(base, definition));

/** The draft and what goes with it: its name and definition, the version
 * it was read from, validateWorkflow's
 * answer and what the forms read (`editing`, once the catalog is there).
 * `changed` says it differs from the version read. */
export function useDraft(
  channelId: string | undefined,
  workflow: Workflow | undefined,
  personal: boolean,
) {
  const kinds = useWorkflowKinds();
  const place = placeOf(channelId, personal);
  const key = draftKey(place, workflow);
  const [kept, keep] = useKeptState<Kept>(key);
  const held: Kept = kept ?? keptOf(workflow);
  const { base, name, labelId } = held;
  const [said, setSaid] = useState('');
  const definition = held.edited ?? base?.definition ?? (kinds.data && firstDraft(kinds.data));
  const whose = whoseOf(channelId, personal, labelId);
  const workspace = whose.scope === 'workspace';
  const request = definition && requestOf(whose, name, definition);
  const validation = useValidation(request);
  const problemText = useProblemText();
  const problems = problemsOf(held, kept !== undefined, validation.data?.problems);
  const editing: Editing | undefined = kinds.data &&
    definition && {
      kinds: kinds.data,
      definition,
      change: (update) => {
        keep({ ...held, edited: update(definition) });
      },
      problemsAt: (at, below = false) =>
        problems
          .filter((p) => p.path === at || (below && p.path.startsWith(`${at}/`)))
          .map(problemText),
      stepKinds: validation.data?.allowed.stepKinds,
      maxBranches: validation.data?.allowed.limits.branchesPerParallel,
      announce: setSaid,
      workspace,
      personal,
      home: {
        scope: whose.scope,
        ...(whose.scope === 'channel' ? { channelId: whose.channelId } : {}),
        ...(base ? { workflowId: base.id } : {}),
      },
    };
  return {
    kinds,
    base,
    name,
    setName: (next: string) => {
      keep({ ...held, name: next });
    },
    /** Starts the draft of a new workflow from a file. */
    fill: (file: WorkflowFile) => {
      keep({ ...held, name: file.name, edited: file.definition, files: (held.files ?? 0) + 1 });
    },
    files: held.files ?? 0,
    labelId,
    setLabel: (next: string) => {
      keep({ ...held, labelId: next });
    },
    workspace,
    personal,
    request,
    validation,
    problemCount: problems.length,
    editing,
    changed: differs(held, definition),
    said,
    /** Forgets the draft once the stored workflow was read anew (reloaded
     * or enabled): the builder shows that one and what is saved after it.
     * A version kept here would hide the newer ones. */
    restart: () => {
      keep(undefined);
    },
    settle: (sent: WorkflowRequest, w: Workflow) => {
      settle(key, place, sent, w);
    },
  };
}

export type Draft = ReturnType<typeof useDraft>;

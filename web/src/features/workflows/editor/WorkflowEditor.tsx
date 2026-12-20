// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Loading, Section, Select, TextField } from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { useKeptState } from '../../../ui/keptState';
import { FormDialog } from '../../../ui/page/dialogs';
import { useLabels } from '../../chat/labels';
import { SaveProblem } from '../conflict';
import { type Workflow, type WorkflowKind, useWorkflowKinds } from '../queries';
import { type Editing, EditingContext } from './context';
import type { Definition } from './draft';
import {
  type WorkflowRequest,
  changesDefinition,
  useProblemText,
  useSaveWorkflow,
  useStoredWorkflow,
  useValidation,
} from './queries';
import { StepList, TriggerCard } from './StepCards';
import './editor.css';

const firstDraft = (kinds: readonly WorkflowKind[]): Definition => ({
  trigger: { kind: kinds.find((k) => k.role === 'trigger')?.kind ?? 'command' },
  steps: [],
});

/** The draft and what goes with it: its name and definition, the version
 * it was read from (a conflict's reload replaces it), validateWorkflow's
 * answer and what the cards read (`editing`, once the catalog is there). */
function useDraft(
  channelId: string | undefined,
  workflow: Workflow | undefined,
  personal: boolean,
) {
  const kinds = useWorkflowKinds();
  // Kept beyond the dialog: the phone and desk layouts mount it anew as
  // a window resizes or a phone turns, and the draft stays.
  const [kept, keep] = useKeptState<Kept>(draftKey(personal ? 'own' : channelId, workflow));
  const held: Kept = kept ?? keptOf(workflow);
  const { base, name, labelId } = held;
  const [said, setSaid] = useState('');
  const definition = held.edited ?? base?.definition ?? (kinds.data && firstDraft(kinds.data));
  const setName = (next: string) => {
    keep({ ...held, name: next });
  };
  const setLabel = (next: string) => {
    keep({ ...held, labelId: next });
  };
  const workspace = channelId === undefined && !personal;
  const request = definition && requestOf(whoseOf(channelId, personal, labelId), name, definition);
  const validation = useValidation(request);
  const problemText = useProblemText();
  const problems = validation.data?.problems;
  const stepKinds = validation.data?.allowed.stepKinds;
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
      stepKinds,
      announce: setSaid,
      workspace,
      personal,
    };
  const restart = (w: Workflow) => {
    keep(keptOf(w));
  };
  const forget = () => {
    keep(undefined);
  };
  return {
    kinds,
    base,
    name,
    setName,
    labelId,
    setLabel,
    workspace,
    request,
    validation,
    editing,
    said,
    restart,
    forget,
  };
}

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

/** Whose a draft is: a channel's, the caller's own (person), or the
 * workspace's, whose place is a label, which the server asks for (problem
 * label) until one is chosen. */
type Whose =
  | { scope: 'channel'; channelId: string }
  | { scope: 'person' }
  | { scope: 'workspace'; labelId: string };

/** What validateWorkflow and saving get. */
function requestOf(whose: Whose, name: string, definition: Definition): WorkflowRequest {
  if (whose.scope === 'workspace') {
    const { labelId } = whose;
    return { scope: 'workspace', ...(labelId ? { labelId } : {}), name, definition };
  }
  return { ...whose, name, definition };
}

const whoseOf = (channelId: string | undefined, personal: boolean, labelId: string): Whose =>
  personal
    ? { scope: 'person' }
    : channelId === undefined
      ? { scope: 'workspace', labelId }
      : { scope: 'channel', channelId };

const draftKey = (channelId: string | undefined, w: Workflow | undefined) =>
  `workflows.draft.${w?.id ?? `new.${channelId ?? 'workspace'}`}`;

/**
 * The list editor (ADR 0037, "Authoring"): a workflow's name, then
 * "When" (its trigger) and "Then" (its steps) as cards in one column,
 * each a form built from the catalog. validateWorkflow runs as the draft
 * changes and marks each problem on its field; what the policy allows
 * limits the step kinds offered. Saving creates the workflow, or writes
 * a new version from the version read (a 409 offers to reload it). A
 * workspace workflow (no channelId, admins alone) names a label as its
 * place, chosen as it is created; its steps act in each run's channel.
 */
export function WorkflowEditor({
  channelId,
  personal = false,
  workflow,
  onClose,
}: {
  /** The channel the workflow is of; undefined for the workspace's and
   * the caller's own. */
  channelId: string | undefined;
  /** The caller's own workflow (scope person), of no channel. */
  personal?: boolean;
  /** The workflow to change; none creates one. */
  workflow?: Workflow;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const draft = useDraft(channelId, workflow, personal);
  const save = useSaveWorkflow(draft.base);
  // A taken name is the name field's problem; the draft stays as it is.
  const nameTaken = save.error instanceof ProblemError && save.error.is('name-taken');
  const close = () => {
    draft.forget();
    onClose();
  };
  return (
    <FormDialog
      title={
        workflow
          ? t('workflows.editor.editTitle', { name: workflow.name })
          : draft.workspace
            ? t('workflows.editor.newWorkspaceTitle')
            : personal
              ? t('workflows.editor.newOwnTitle')
              : t('workflows.editor.newTitle')
      }
      eyebrow={t('workflows.record.eyebrow')}
      submitLabel={draft.base ? t('workflows.editor.save') : t('workflows.editor.create')}
      pending={save.isPending}
      canSubmit={draft.request !== undefined && draft.name.trim() !== ''}
      onSubmit={() => {
        if (draft.request) save.mutate(draft.request, { onSuccess: close });
      }}
      onClose={close}
    >
      {draft.editing ? (
        <EditingContext value={draft.editing}>
          <Fields
            draft={draft}
            nameTaken={nameTaken}
            onName={() => {
              if (nameTaken) save.reset();
            }}
          />
          <SaveError
            base={draft.base}
            personal={personal}
            error={nameTaken ? null : save.error}
            restart={(w) => {
              draft.restart(w);
              save.reset();
            }}
          />
        </EditingContext>
      ) : draft.kinds.error ? (
        <ErrorText error={draft.kinds.error} />
      ) : (
        <Loading label={t('ui.loading')} />
      )}
    </FormDialog>
  );
}

function Fields({
  draft,
  nameTaken,
  onName,
}: {
  draft: ReturnType<typeof useDraft>;
  /** The last save met another workflow of this name. */
  nameTaken: boolean;
  onName: () => void;
}) {
  const { t } = useTranslation();
  const nameId = useId();
  const editing = draft.editing;
  if (!editing) return null;
  const taken = nameTaken ? t('workflows.editor.nameTaken') : '';
  const nameProblems = [...editing.problemsAt('/name'), ...(taken ? [taken] : [])];
  const listProblems = editing.problemsAt('/definition/steps');
  const count = draft.validation.data?.problems.length ?? 0;
  const takesOver = draft.base !== undefined && changesDefinition(draft.base, editing.definition);
  return (
    <>
      <TextField
        id={nameId}
        label={t('workflows.editor.name')}
        required
        maxLength={80}
        value={draft.name}
        {...(nameProblems.length > 0
          ? { hint: nameProblems.join(' '), hintTone: 'error' as const }
          : {})}
        onChange={(e) => {
          draft.setName(e.target.value);
          onName();
        }}
      />
      {draft.workspace && (
        <LabelField
          labelId={draft.labelId}
          fixed={draft.base !== undefined}
          problems={editing.problemsAt('/labelId')}
          onChange={draft.setLabel}
        />
      )}
      <Section title={t('workflows.editor.when')} heading={3}>
        <TriggerCard />
      </Section>
      <Section title={t('workflows.editor.then')} heading={3}>
        {listProblems.length > 0 && (
          <p className="workflow-editor-problem">{listProblems.join(' ')}</p>
        )}
        <StepList list={['steps']} depth={0} />
      </Section>
      {takesOver && <p className="workflow-editor-note">{t('workflows.editor.takesOver')}</p>}
      <p role="status" className="visually-hidden">
        {[draft.said, taken, count > 0 ? t('workflows.editor.problems', { count }) : '']
          .filter(Boolean)
          .join(' ')}
      </p>
      <ErrorText error={draft.validation.error} />
    </>
  );
}

/** A workspace workflow's place: a label of the workspace, which brings
 * it to every channel the label is on. It is chosen as the workflow is
 * created and stays. */
function LabelField({
  labelId,
  fixed,
  problems,
  onChange,
}: {
  labelId: string;
  fixed: boolean;
  problems: string[];
  onChange: (labelId: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const labels = useLabels();
  const hint = problems.length > 0 ? problems.join(' ') : t('workflows.editor.labelHint');
  return (
    <>
      <Select
        id={id}
        label={t('workflows.editor.label')}
        hint={hint}
        hintTone={problems.length > 0 ? 'error' : 'neutral'}
        required
        disabled={fixed}
        value={labelId}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      >
        <option value="">{t('workflows.editor.choose')}</option>
        {labels.data?.map((l) => (
          <option key={l.id} value={l.id}>
            {l.name}
          </option>
        ))}
      </Select>
      <ErrorText error={labels.error} />
    </>
  );
}

/** Why the last save failed (a taken name the name field says): a
 * version written meanwhile offers to reload it; a new workflow's other
 * 409 is a full channel, or a person holding as many of their own as
 * allowed; a 403 for one's own is the policy turning them off. */
function SaveError({
  base,
  personal,
  error,
  restart,
}: {
  base: Workflow | undefined;
  personal: boolean;
  error: Error | null;
  restart: (w: Workflow) => void;
}) {
  const { t } = useTranslation();
  const stored = useStoredWorkflow(base?.id);
  if (!base) {
    return (
      <ErrorText
        error={error}
        invalid={t('workflows.editor.invalid')}
        conflict={t(personal ? 'workflows.own.full' : 'workflows.editor.channelFull')}
        forbidden={t(personal ? 'workflows.own.off' : 'workflows.editor.forbidden')}
      />
    );
  }
  return (
    <SaveProblem
      error={error}
      conflict={t('workflows.editor.conflict')}
      invalid={t('workflows.editor.invalid')}
      reload={stored.refetch}
      restart={restart}
    />
  );
}

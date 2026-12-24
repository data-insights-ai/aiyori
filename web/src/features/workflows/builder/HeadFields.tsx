// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  PageHeader,
  PageHeaderAside,
  PageHeaderTitle,
  Select,
  TextField,
} from '@data-insights-ai/ui';
import { type ComponentProps, type ReactNode, useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { usePhoneLayout } from '../../../ui/media';
import { TopBar } from '../../../ui/page/TopBar';
import { useLabels } from '../../chat/labels';
import { SaveProblem } from '../../../ui/page/conflict';
import { changesDefinition, useEditing, useStoredWorkflow } from '../editor';
import type { Workflow } from '../queries';
import type { Draft } from './draftState';

/** The page's head: its title, the way back to the list that opened it
 * and "Save version": at a desk beside the title, on a phone a top bar
 * with its back arrow and the screen's one action. */
export function BuilderHead({
  title,
  back,
  backLabel,
  action,
}: {
  title: string;
  /** The link back, such as `<Link to="/admin/workflows" />`. */
  back: ComponentProps<typeof TopBar>['back'];
  /** Where it goes: "Workflows". */
  backLabel: string;
  action: ReactNode;
}) {
  const phone = usePhoneLayout();
  if (phone) return <TopBar title={title} back={back} backLabel={backLabel} action={action} />;
  return (
    <PageHeader>
      <PageHeaderTitle>{title}</PageHeaderTitle>
      <PageHeaderAside>
        <Button variant="secondary" render={back}>
          {backLabel}
        </Button>
        {action}
      </PageHeaderAside>
    </PageHeader>
  );
}

/** The workflow's name, a workspace workflow's label, the note that
 * saving changed steps takes the workflow over, and how many problems
 * validateWorkflow found. */
export function NameFields({
  draft,
  nameTaken,
  onName,
}: {
  draft: Draft;
  /** The last save met another workflow of this name. */
  nameTaken: boolean;
  onName: () => void;
}) {
  const { t } = useTranslation();
  const nameId = useId();
  const editing = useEditing();
  const taken = nameTaken ? t('workflows.editor.nameTaken') : '';
  const nameProblems = [...editing.problemsAt('/name'), ...(taken ? [taken] : [])];
  const listProblems = editing.problemsAt('/definition/steps');
  const count = draft.problemCount;
  // A proposed workflow is its person's already.
  const takesOver =
    draft.base !== undefined &&
    !draft.base.proposal &&
    changesDefinition(draft.base, editing.definition);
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
      {listProblems.length > 0 && (
        <p className="workflow-editor-problem">{listProblems.join(' ')}</p>
      )}
      {takesOver && <p className="workflow-editor-note">{t('workflows.editor.takesOver')}</p>}
      {draft.changed && draft.base !== undefined && (
        <p className="workflow-editor-note">{t('workflows.builder.draft')}</p>
      )}
      <p role="status" className="visually-hidden">
        {[taken, count > 0 ? t('workflows.editor.problems', { count }) : '']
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
 * 409 is a full channel. */
export function SaveError({
  base,
  error,
  restart,
}: {
  base: Workflow | undefined;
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
        conflict={t('workflows.editor.channelFull')}
        forbidden={t('workflows.editor.forbidden')}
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

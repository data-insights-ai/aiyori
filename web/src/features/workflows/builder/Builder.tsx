// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Loading, Section, Stack } from '@data-insights-ai/ui';
import { type ComponentProps, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ProblemError } from '../../../api/problem';
import { ErrorText } from '../../../ui/ErrorText';
import { saysError } from '../../../ui/failedChanges';
import { usePhoneLayout } from '../../../ui/media';
import {
  EditingContext,
  type Path,
  samePath,
  useEditing,
  useKindLabel,
  useSaveWorkflow,
} from '../editor';
import { ImportFile } from '../file';
import type { Workflow } from '../queries';
import { type Draft, useDraft } from './draftState';
import { BuilderGraph } from './Graph';
import { BuilderHead, NameFields, SaveError } from './HeadFields';
import { StepList } from './Outline';
import { DiscardDraft, ProposedDraft } from './ProposedDraft';
import { type Selection, SelectionContext, useSelection } from './selection';
import { AddStepDialog, MoveToBranchDialog } from './StepDialogs';
import { StepPanel } from './StepPanel';
import './builder.css';

/** A dialog the list opened: a new step at a drop point, or a step to
 * move to another branch. */
type Opened = { add: { list: Path; index: number } } | { move: Path } | null;

/**
 * The workflow builder (docs/explanation/workflows.md, "Authoring"): a page of its own with
 * the workflow's name, its list ("When" and "Then") and the selected
 * step's form in a panel beside it; on a desk the graph stands beside the
 * list and shares its selection. Changes are a draft until
 * "Save version"; validateWorkflow marks each problem on its step and
 * its field. `onSaved` gets the version saved (a new workflow's first).
 */
export function Builder({
  channelId,
  personal = false,
  workflow,
  back,
  backLabel,
  onSaved,
}: {
  /** The channel the workflow is of; undefined for the workspace's. */
  channelId: string | undefined;
  /** A person's own workflow, which has neither channel nor label. */
  personal?: boolean;
  /** The workflow to change; none creates one. */
  workflow?: Workflow | undefined;
  /** The link back to the list that opened it, and where it goes. */
  back: ComponentProps<typeof BuilderHead>['back'];
  backLabel: string;
  onSaved: (saved: Workflow) => void;
}) {
  const { t } = useTranslation();
  const draft = useDraft(channelId, workflow, personal);
  const { save, submit, saved, nameTaken } = useSaveVersion(draft, onSaved);
  // Who reads a workflow but may not manage it (the record hides Edit,
  // the address does not) sees it as it is and saves nothing.
  const readOnly = workflow !== undefined && !workflow.manageable;
  // The head stays the same element while the kinds load, so its title
  // and the focus on its link outlast the loading.
  return (
    <Stack gap={24}>
      <BuilderHead
        title={workflow?.name ?? t('workflows.editor.newTitle')}
        back={back}
        backLabel={backLabel}
        action={
          <Button
            loading={save.isPending}
            disabled={
              readOnly || !draft.changed || draft.request === undefined || draft.name.trim() === ''
            }
            onClick={submit}
          >
            {t('workflows.builder.saveVersion')}
          </Button>
        }
      />
      {draft.editing ? (
        <EditingContext value={draft.editing}>
          {readOnly && <p>{t('workflows.builder.readOnly')}</p>}
          <ProposedDraft draft={draft} />
          {workflow === undefined && <ImportFile imported={draft.files > 0} onRead={draft.fill} />}
          <NameFields
            draft={draft}
            nameTaken={nameTaken}
            onName={() => {
              if (nameTaken) save.reset();
            }}
          />
          <SaveError
            base={draft.base}
            error={nameTaken ? null : save.error}
            restart={() => {
              draft.restart();
              save.reset();
            }}
          />
          {/* What the forms and the selection hold is of the draft before the file. */}
          <Layout key={draft.files} />
          {draft.base?.proposal && <DiscardDraft workflow={draft.base} />}
          <p role="status" className="visually-hidden">
            {[draft.said, saved].filter(Boolean).join(' ')}
          </p>
        </EditingContext>
      ) : draft.kinds.error ? (
        <ErrorText error={draft.kinds.error} />
      ) : (
        <Loading label={t('ui.loading')} />
      )}
    </Stack>
  );
}

/** "Save version": the draft as a new version, or a new workflow; the
 * draft is then done with but for what was changed meanwhile
 * (draftState), and a status line says which version was saved. A
 * taken name is the name field's problem, and the draft stays. */
function useSaveVersion(draft: Draft, onSaved: (saved: Workflow) => void) {
  const { t } = useTranslation();
  const save = useSaveWorkflow(draft.base, draft.settle);
  const [saved, setSaved] = useState('');
  const nameTaken = save.error instanceof ProblemError && save.error.is('name-taken');
  if (nameTaken) saysError(save.error);
  const submit = () => {
    if (!draft.request) return;
    save.mutate(draft.request, {
      onSuccess: (w) => {
        setSaved(t('workflows.builder.saved', { version: w.version }));
        onSaved(w);
      },
    });
  };
  return { save, submit, saved, nameTaken };
}

/** The list, the graph beside it on a desk, and the panel of the
 * selected step, with the dialogs the list opens. */
function Layout() {
  const phone = usePhoneLayout();
  const [selected, setSelected] = useState<Path>(['trigger']);
  // On a phone the form is a dialog over the list, open once chosen.
  const [panelOpen, setPanelOpen] = useState(false);
  const [opened, setOpened] = useState<Opened>(null);
  const select = (path: Path) => {
    setSelected(path);
    setPanelOpen(true);
  };
  const selection: Selection = {
    selected,
    select,
    follow: setSelected,
    addAt: (list, index) => {
      setOpened({ add: { list, index } });
    },
    moveToBranch: (path) => {
      setOpened({ move: path });
    },
  };
  const close = () => {
    setOpened(null);
  };
  return (
    <SelectionContext value={selection}>
      <div className="workflow-builder" data-graph={!phone || undefined}>
        {!phone && (
          <div className="workflow-builder-graph">
            <BuilderGraph />
          </div>
        )}
        <ListColumn />
        <StepPanel
          open={panelOpen}
          onClose={() => {
            setPanelOpen(false);
          }}
        />
      </div>
      {opened && 'add' in opened && (
        <AddStepDialog
          list={opened.add.list}
          index={opened.add.index}
          onAdded={(path) => {
            close();
            select(path);
          }}
          onClose={close}
        />
      )}
      {opened && 'move' in opened && (
        <MoveToBranchDialog
          path={opened.move}
          onMoved={(path) => {
            close();
            setSelected(path);
          }}
          onClose={close}
        />
      )}
    </SelectionContext>
  );
}

/** "When" with the trigger's row, then "Then" with the steps. */
function ListColumn() {
  const { t } = useTranslation();
  return (
    <div className="workflow-builder-outline">
      <Section title={t('workflows.editor.when')} heading={2}>
        <TriggerRow />
      </Section>
      <Section title={t('workflows.editor.then')} heading={2}>
        <StepList list={['steps']} depth={0} />
      </Section>
    </div>
  );
}

function TriggerRow() {
  const label = useKindLabel();
  const { definition } = useEditing();
  const { selected, select } = useSelection();
  const current = samePath(selected, ['trigger']);
  return (
    <div className="workflow-builder-step" data-selected={current || undefined}>
      <Button
        variant="ghost"
        wrap
        className="workflow-builder-select"
        aria-current={current ? 'step' : undefined}
        onClick={() => {
          select(['trigger']);
        }}
      >
        {label('trigger', definition.trigger.kind)}
      </Button>
    </div>
  );
}

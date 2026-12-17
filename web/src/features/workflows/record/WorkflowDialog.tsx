// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  ConfirmDialog,
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { Collection, RecordRow } from '../../../ui/lists/collection';
import { DangerPanel, SideDialog } from '../../../ui/page/dialogs';
import { useListTime } from '../../people/preferences';
import { type Workflow, useWorkflowRuns } from '../queries';
import { useDeleteWorkflow, useSetEnabled } from './actions';
import { RunState, WorkflowState, stateOf, useOwner, useReason, useTrigger } from './describe';
import { WorkflowAutonomy } from './WorkflowAutonomy';

/** An action of the record that opens a dialog in its place. */
export type Back = 'edit' | 'start';

/**
 * A workflow opened from its row: its state, what starts it, whom it acts
 * for and why the engine paused it, its own autonomy, then its latest
 * runs, each opening the run. Everyone who reads the channel sees it; its
 * managers turn it on and off (on again resumes a paused one), set its
 * autonomy, start a command's run and delete it. `channel` names its channel where the page does not (the
 * admins' overview).
 */
export function WorkflowDialog({
  workflow,
  channel,
  onRun,
  onStart,
  onEdit,
  onClose,
  back,
}: {
  workflow: Workflow;
  channel?: ReactNode;
  onRun: (runId: string) => void;
  onStart: () => void;
  /** Opens the editor of its trigger and steps. */
  onEdit: () => void;
  onClose: () => void;
  /** The action whose dialog replaced this one and closed: the focus
   * comes back to its button. */
  back?: Back | undefined;
}) {
  const { t } = useTranslation();
  const trigger = useTrigger();
  const owner = useOwner();
  const reason = useReason();
  return (
    <SideDialog
      size="lg"
      eyebrow={t('workflows.record.eyebrow')}
      title={workflow.name}
      lede={trigger(workflow)}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="columns">
          <Fact label={t('workflows.record.state')}>
            <WorkflowState workflow={workflow} />
          </Fact>
          {channel !== undefined && <Fact label={t('workflows.record.channel')}>{channel}</Fact>}
          <Fact label={t('workflows.record.owner')}>{owner(workflow)}</Fact>
          {workflow.pausedReason && (
            <Fact label={t('workflows.record.pausedReason')} wide>
              {reason(workflow.pausedReason)}
            </Fact>
          )}
          <Fact label={t('workflows.record.version')}>{workflow.version}</Fact>
        </FactList>
        <WorkflowActions workflow={workflow} onStart={onStart} onEdit={onEdit} back={back} />
        <WorkflowAutonomy workflow={workflow} />
        <Runs workflow={workflow} onRun={onRun} />
        {workflow.manageable && <DeleteWorkflow workflow={workflow} onDeleted={onClose} />}
      </Stack>
    </SideDialog>
  );
}

/** Edit and turn on, resume or turn off for the managers; start for
 * anyone where the trigger is a command and the workflow is on, as the
 * server lets whoever may post there start it. */
function WorkflowActions({
  workflow,
  onStart,
  onEdit,
  back,
}: {
  workflow: Workflow;
  onStart: () => void;
  onEdit: () => void;
  back: Back | undefined;
}) {
  const { t } = useTranslation();
  const setEnabled = useSetEnabled(workflow);
  const state = stateOf(workflow);
  const command = workflow.definition.trigger.kind === 'command' && workflow.enabled;
  if (!workflow.manageable && !command) return null;
  const toggle = { on: 'turnOff', off: 'turnOn', paused: 'resume' }[state];
  return (
    <Stack gap={8}>
      <Toolbar>
        {workflow.manageable && (
          <Button
            variant="secondary"
            data-autofocus={back === 'edit' || undefined}
            onClick={onEdit}
          >
            {t('workflows.record.edit')}
          </Button>
        )}
        {workflow.manageable && (
          <Button
            variant="secondary"
            loading={setEnabled.isPending}
            onClick={() => {
              setEnabled.mutate(!workflow.enabled);
            }}
          >
            {t(`workflows.record.${toggle}`)}
          </Button>
        )}
        {command && (
          <Button
            variant="secondary"
            data-autofocus={back === 'start' || undefined}
            onClick={onStart}
          >
            {t('workflows.record.start')}
          </Button>
        )}
      </Toolbar>
      <ErrorText error={setEnabled.error} conflict={t('workflows.record.conflict')} />
    </Stack>
  );
}

/** The workflow's latest runs, the newest first; a row opens the run. */
function Runs({ workflow, onRun }: { workflow: Workflow; onRun: (runId: string) => void }) {
  const { t } = useTranslation();
  const runs = useWorkflowRuns(workflow.id);
  const when = useListTime();
  const reason = useReason();
  return (
    <Collection
      title={t('workflows.runs.title')}
      pending={runs.isPending}
      error={<ErrorText error={runs.error} />}
      empty={
        runs.data?.length === 0 && {
          title: t('workflows.runs.none'),
          body: t('workflows.runs.noneBody'),
        }
      }
    >
      {runs.data?.map((r) => (
        <RecordRow
          key={r.id}
          title={when(r.createdAt)}
          onOpen={() => {
            onRun(r.id);
          }}
        >
          <RecordDetail>
            {[t(`workflows.runTrigger.${r.trigger}`), r.error ? reason(r.error) : '']
              .filter(Boolean)
              .join(' · ')}
          </RecordDetail>
          <RecordStatus>
            <RunState state={r.state} />
          </RecordStatus>
        </RecordRow>
      ))}
    </Collection>
  );
}

/** Deleting a workflow asks first: its versions and runs go with it. */
function DeleteWorkflow({ workflow, onDeleted }: { workflow: Workflow; onDeleted: () => void }) {
  const { t } = useTranslation();
  const remove = useDeleteWorkflow(workflow);
  const [asking, setAsking] = useState(false);
  const title = t('workflows.delete.title', { name: workflow.name });
  return (
    <DangerPanel
      actions={[
        {
          title,
          body: t('workflows.delete.body'),
          label: t('workflows.delete.action'),
          onClick: () => {
            setAsking(true);
          },
        },
      ]}
    >
      <ErrorText error={remove.error} />
      <ConfirmDialog
        open={asking}
        tone="danger"
        title={title}
        body={t('workflows.delete.body')}
        confirmLabel={t('workflows.delete.action')}
        cancelLabel={t('ui.cancel')}
        busy={remove.isPending}
        onConfirm={() => {
          remove.mutate(undefined, {
            onSuccess: onDeleted,
            onSettled: () => {
              setAsking(false);
            },
          });
        }}
        onClose={() => {
          setAsking(false);
        }}
      />
    </DangerPanel>
  );
}

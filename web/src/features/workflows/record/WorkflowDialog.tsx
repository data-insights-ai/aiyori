// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Fact,
  FactList,
  RecordDetail,
  RecordStatus,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { saveFile } from '../../../api/download';
import { ErrorText } from '../../../ui/ErrorText';
import { Collection, RecordRow } from '../../../ui/lists/collection';
import { ConfirmedRemoval, SideDialog } from '../../../ui/page/dialogs';
import { useListTime } from '../../people/preferences';
import { type Workflow, useWorkflowRuns } from '../queries';
import { RunState, useReason } from '../run';
import { writeWorkflowFile } from '../file';
import { useWorkflowName } from '../workflowName';
import { useDeleteWorkflow, useResumeIn, useSetEnabled } from './actions';
import { AgentsThere } from './AgentsThere';
import { ChannelPauses } from './ChannelPauses';
import {
  WorkflowState,
  stateOf,
  useCommandShadowed,
  useCommandTaken,
  useLabelOf,
  useOwner,
  useTrigger,
} from './describe';
import { WorkflowEndpoints } from '../endpoints';
import { WorkflowAutonomy } from './WorkflowAutonomy';

/** An action of the record that opens a dialog in its place. */
export type Back = 'start';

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
  /** Opens the builder of its trigger and steps. */
  onEdit: () => void;
  onClose: () => void;
  /** The action whose dialog replaced this one and closed: the focus
   * comes back to its button. */
  back?: Back | undefined;
}) {
  const { t } = useTranslation();
  const name = useWorkflowName();
  const trigger = useTrigger();
  const owner = useOwner();
  const reason = useReason();
  const label = useLabelOf()(workflow);
  const takenIn = useCommandTaken();
  const shadowed = useCommandShadowed();
  const taken = takenIn(workflow) ?? shadowed(workflow);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('workflows.record.eyebrow')}
      title={name(workflow)}
      lede={trigger(workflow)}
      onClose={onClose}
    >
      <Stack gap={24}>
        <FactList layout="columns">
          <Fact label={t('workflows.record.state')}>
            <WorkflowState workflow={workflow} />
          </Fact>
          {label !== undefined && <Fact label={t('workflows.record.place')}>{label}</Fact>}
          {label === undefined && channel !== undefined && (
            <Fact label={t('workflows.record.channel')}>{channel}</Fact>
          )}
          <Fact label={t('workflows.record.owner')}>{owner(workflow)}</Fact>
          {workflow.pausedReason && (
            <Fact label={t('workflows.record.pausedReason')} wide>
              {reason(workflow.pausedReason)}
            </Fact>
          )}
          {taken !== undefined && (
            <Fact label={t('workflows.record.commandTaken')} wide>
              {taken}
            </Fact>
          )}
          <Fact label={t('workflows.record.version')}>{workflow.version}</Fact>
        </FactList>
        <AgentsThere workflow={workflow} />
        <WorkflowActions workflow={workflow} onStart={onStart} onEdit={onEdit} back={back} />
        {/* A channel's list shows only its own pause: the overview lists them all. */}
        {workflow.channelId === undefined && <ChannelPauses workflow={workflow} />}
        {/* A built-in one follows the channel's. */}
        {!workflow.builtIn && <WorkflowAutonomy workflow={workflow} />}
        <WorkflowEndpoints workflow={workflow} />
        <Runs workflow={workflow} onRun={onRun} />
        {workflow.manageable && <DeleteWorkflow workflow={workflow} onDeleted={onClose} />}
      </Stack>
    </SideDialog>
  );
}

/** Edit (not a built-in one, whose settings stand below the list) and turn on, resume or turn off for the managers; start for
 * anyone where the trigger is a command and the workflow is on, as the
 * server lets whoever may post there start it; and export its file for
 * whoever reads it. A workspace workflow
 * paused in this channel alone resumes here alone. */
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
  const resumeIn = useResumeIn(workflow);
  const state = stateOf(workflow);
  const command = workflow.definition.trigger.kind === 'command' && workflow.enabled;
  const pausedHere = workflow.pauses?.find((p) => p.channelId === workflow.channelId);
  if (!workflow.manageable && !command && workflow.builtIn) return null;
  const toggle = pausedHere
    ? 'resumeHere'
    : { on: 'turnOff', off: 'turnOn', paused: 'resume' }[state];
  return (
    <Stack gap={8}>
      <Toolbar>
        {workflow.manageable && !workflow.builtIn && (
          <Button variant="secondary" onClick={onEdit}>
            {t('workflows.record.edit')}
          </Button>
        )}
        {workflow.manageable && (
          <Button
            variant="secondary"
            loading={setEnabled.isPending || resumeIn.isPending}
            onClick={() => {
              if (pausedHere) resumeIn.mutate(pausedHere.channelId);
              else setEnabled.mutate(!workflow.enabled);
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
        {!workflow.builtIn && (
          <Button
            variant="secondary"
            onClick={() => {
              const file = writeWorkflowFile(workflow);
              saveFile(file.content, file.name);
            }}
          >
            {t('workflows.file.export')}
          </Button>
        )}
      </Toolbar>
      <ErrorText
        error={setEnabled.error ?? resumeIn.error}
        conflict={t('workflows.record.conflict')}
      />
    </Stack>
  );
}

/** The workflow's latest runs, the newest first; a row opens the run. */
function Runs({ workflow, onRun }: { workflow: Workflow; onRun: (runId: string) => void }) {
  const { t } = useTranslation();
  const runs = useWorkflowRuns(workflow);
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
  const name = useWorkflowName();
  const remove = useDeleteWorkflow(workflow);
  return (
    <ConfirmedRemoval
      title={t('workflows.delete.title', { name: name(workflow) })}
      body={t('workflows.delete.body')}
      label={t('workflows.delete.action')}
      confirmLabel={t('workflows.delete.action')}
      pending={remove.isPending}
      error={<ErrorText error={remove.error} />}
      remove={(close) => {
        remove.mutate(undefined, { onSuccess: onDeleted, onSettled: close });
      }}
    />
  );
}

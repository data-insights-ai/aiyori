// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Fact, FactList, Loading, Stack, Toolbar } from '@data-insights-ai/ui';
import { ArrowLeft } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SideDialog } from '../../../ui/page/dialogs';
import { useListTime } from '../../people/preferences';
import {
  type Workflow,
  type WorkflowRun,
  useRunDefinition,
  useWorkflowKinds,
  useWorkflowRun,
} from '../queries';
import { useWorkflowName } from '../workflowName';
import { useRunAction } from './actions';
import { RunState, useCost, useReason } from './describe';
import { RunCall } from './RunCall';
import { ReachedSteps, RunSteps } from './RunSteps';
import './run.css';

/**
 * One run of a workflow: its state, what waits for a yes, then the workflow's steps as the
 * builder shows them, each with its state, times, why it failed and the
 * message it posted. Its managers cancel a run that has not ended and
 * retry one that failed; its cost and data are theirs to read.
 */
export function RunView({
  workflow,
  runId,
  onBack,
  onClose,
}: {
  workflow: Workflow;
  runId: string;
  onBack: () => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const name = useWorkflowName()(workflow);
  const run = useWorkflowRun(runId);
  return (
    <SideDialog size="lg" eyebrow={t('workflows.run.eyebrow')} title={name} onClose={onClose}>
      <Stack gap={16}>
        <div>
          <Button variant="secondary" size="sm" wrap onClick={onBack}>
            <ArrowLeft aria-hidden />
            {t('workflows.run.back', { name })}
          </Button>
        </div>
        <ErrorText error={run.error} />
        {run.data && <RunDetail run={run.data} workflow={workflow} />}
      </Stack>
    </SideDialog>
  );
}

function RunDetail({ run, workflow }: { run: WorkflowRun; workflow: Workflow }) {
  const { t } = useTranslation();
  const when = useListTime();
  const reason = useReason();
  const cost = useCost()(run);
  return (
    <Stack gap={16}>
      <FactList layout="columns">
        <Fact label={t('workflows.run.state')}>
          <RunState state={run.state} />
        </Fact>
        <Fact label={t('workflows.run.trigger')}>{t(`workflows.runTrigger.${run.trigger}`)}</Fact>
        <Fact label={t('workflows.run.started')}>{when(run.createdAt)}</Fact>
        {run.endedAt && <Fact label={t('workflows.run.ended')}>{when(run.endedAt)}</Fact>}
        {run.waitUntil && <Fact label={t('workflows.run.waitUntil')}>{when(run.waitUntil)}</Fact>}
        {run.error && <Fact label={t('workflows.run.error')}>{reason(run.error)}</Fact>}
        {cost && <Fact label={t('workflows.run.cost')}>{cost}</Fact>}
        <Fact label={t('workflows.run.version')}>{run.version}</Fact>
      </FactList>
      {run.steps.map((s) => s.call && <RunCall key={s.path} call={s.call} />)}
      {workflow.manageable && <RunActions run={run} />}
      <section aria-labelledby={`steps-${run.id}`}>
        <Stack gap={8}>
          <h3 id={`steps-${run.id}`}>{t('workflows.run.steps')}</h3>
          {run.steps.length === 0 && <p className="hint">{t('workflows.run.noSteps')}</p>}
          <StepsOfVersion run={run} workflow={workflow} labelledBy={`steps-${run.id}`} />
        </Stack>
      </section>
    </Stack>
  );
}

/** The steps of the version the run runs; only those it reached when that
 * version cannot be read. */
function StepsOfVersion({
  run,
  workflow,
  labelledBy,
}: {
  run: WorkflowRun;
  workflow: Workflow;
  labelledBy: string;
}) {
  const { t } = useTranslation();
  const definition = useRunDefinition(workflow, run.version);
  const kinds = useWorkflowKinds();
  if (definition.data && kinds.data)
    return (
      <RunSteps run={run} definition={definition.data} kinds={kinds.data} labelledBy={labelledBy} />
    );
  if (definition.isPending || kinds.isPending) return <Loading label={t('ui.loading')} />;
  return <ReachedSteps run={run} labelledBy={labelledBy} />;
}

/** Cancel a run that has not ended; retry one that failed. */
function RunActions({ run }: { run: WorkflowRun }) {
  const { t } = useTranslation();
  const cancel = useRunAction(run, 'cancel');
  const retry = useRunAction(run, 'retry');
  const open = !run.endedAt;
  const failed = run.state === 'failed';
  if (!open && !failed) return null;
  return (
    <Stack gap={8}>
      <Toolbar>
        {open && (
          <Button
            variant="secondary"
            loading={cancel.isPending}
            onClick={() => {
              cancel.mutate();
            }}
          >
            {t('workflows.run.cancel')}
          </Button>
        )}
        {failed && (
          <Button
            variant="secondary"
            loading={retry.isPending}
            onClick={() => {
              retry.mutate();
            }}
          >
            {t('workflows.run.retry')}
          </Button>
        )}
      </Toolbar>
      <ErrorText error={cancel.error ?? retry.error} conflict={t('workflows.run.conflict')} />
    </Stack>
  );
}

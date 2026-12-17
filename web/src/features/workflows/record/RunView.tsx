// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Fact,
  FactList,
  RecordActions,
  RecordCard,
  RecordDetail,
  RecordStatus,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { ArrowLeft } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { SideDialog } from '../../../ui/page/dialogs';
import { useListTime } from '../../people/preferences';
import { type Workflow, type WorkflowRun, useWorkflowRun } from '../queries';
import { useRunAction } from './actions';
import { RunState, useCost, useReason } from './describe';
import './record.css';

type Step = WorkflowRun['steps'][number];

/** How deep a step sits: /steps/1 is the list's, /steps/1/then/0 a
 * condition's. */
const depthOf = (path: string) => Math.min(3, Math.max(0, (path.split('/').length - 3) / 2));

/**
 * One run of a workflow as the list of its steps, each with its state,
 * times, why it failed and the message it posted: the same list as the
 * editor's, so it reads at 320 px and in reading order. Its managers
 * cancel a run that has not ended and retry one that failed; its cost
 * and data are theirs to read.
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
  const run = useWorkflowRun(runId);
  return (
    <SideDialog
      size="lg"
      eyebrow={t('workflows.run.eyebrow')}
      title={workflow.name}
      onClose={onClose}
    >
      <Stack gap={16}>
        <div>
          <Button variant="secondary" size="sm" onClick={onBack}>
            <ArrowLeft aria-hidden />
            {t('workflows.run.back', { name: workflow.name })}
          </Button>
        </div>
        <ErrorText error={run.error} />
        {run.data && <RunDetail run={run.data} manage={workflow.manageable} />}
      </Stack>
    </SideDialog>
  );
}

function RunDetail({ run, manage }: { run: WorkflowRun; manage: boolean }) {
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
      {manage && <RunActions run={run} />}
      <section aria-labelledby={`steps-${run.id}`}>
        <Stack gap={8}>
          <h3 id={`steps-${run.id}`}>{t('workflows.run.steps')}</h3>
          {run.steps.length === 0 ? (
            <p className="hint">{t('workflows.run.noSteps')}</p>
          ) : (
            <ol className="workflow-steps" aria-labelledby={`steps-${run.id}`}>
              {run.steps.map((s) => (
                <li key={s.path} data-depth={depthOf(s.path)}>
                  <StepRow step={s} />
                </li>
              ))}
            </ol>
          )}
        </Stack>
      </section>
    </Stack>
  );
}

/** A step: its id and kind, its state, when it ran, why it failed and the
 * message it posted. */
function StepRow({ step }: { step: Step }) {
  const { t } = useTranslation();
  const when = useListTime();
  const reason = useReason();
  const detail = [
    t(`workflows.kind.${step.kind}`),
    when(step.startedAt),
    step.error ? reason(step.error) : '',
  ].filter(Boolean);
  return (
    <RecordCard layout="row" heading={false} title={step.stepId}>
      <RecordStatus>
        <RunState state={step.state} />
      </RecordStatus>
      <RecordDetail>{detail.join(' · ')}</RecordDetail>
      {step.messageId && (
        <RecordActions>
          <Link
            to="/messages/$messageId"
            params={{ messageId: step.messageId }}
            aria-label={t('workflows.run.openMessageOf', { step: step.stepId })}
          >
            {t('workflows.run.openMessage')}
          </Link>
        </RecordActions>
      )}
    </RecordCard>
  );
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

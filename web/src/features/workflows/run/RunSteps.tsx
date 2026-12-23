// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  RecordActions,
  RecordCard,
  RecordDetail,
  RecordStatus,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePhoneLayout } from '../../../ui/media';
import { useListTime } from '../../people/preferences';
import {
  type Path,
  type WorkflowNode,
  Heading,
  at,
  samePath,
  stepListsOf,
  useKindLabel,
} from '../editor';
import { WorkflowGraph, flowOf, useListTitle } from '../graph';
import type { WorkflowKind, WorkflowRun } from '../queries';
import { RunState, useReason } from './describe';
import {
  type Definition,
  type ReachedStep,
  branchTaken,
  flowState,
  passedBy,
  reached,
  stepState,
} from './progress';

/** What the graph and the list of a run show: the version it runs, and
 * the step picked in the graph. */
interface Shown {
  run: WorkflowRun;
  definition: Definition;
  kinds: readonly WorkflowKind[];
  picked: Path | undefined;
}

/**
 * A run's steps as the builder shows the workflow (docs/explanation/workflows.md,
 * "Authoring"): on a desk the graph above the list, on a phone the list
 * alone, both the version the run runs, with each step's state and the
 * branch taken. A step picked in the graph is marked in the list and
 * scrolled to.
 */
export function RunSteps({
  run,
  definition,
  kinds,
  labelledBy,
}: Omit<Shown, 'picked'> & { labelledBy: string }) {
  const phone = usePhoneLayout();
  const [picked, setPicked] = useState<Path>();
  const shown = { run, definition, kinds, picked };
  return (
    <Stack gap={16}>
      {!phone && <RunGraph {...shown} onPick={setPicked} />}
      <Steps {...shown} list={['steps']} depth={0} labelledBy={labelledBy} />
    </Stack>
  );
}

function RunGraph({
  run,
  definition,
  kinds,
  picked,
  onPick,
}: Shown & { onPick: (path: Path) => void }) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const title = useListTitle(kinds);
  const taken = useTaken();
  const flow = flowOf(definition, kinds, {
    kindLabel: (kind) => label('step', kind),
    title,
    mark: (path) => {
      const state = flowState(run, reached(run, path));
      return state === undefined ? {} : { state };
    },
    branchLabel: (name, list) => taken(name, branchTaken(run, definition, list)),
  });
  return (
    <WorkflowGraph
      label={t('workflows.run.graph')}
      flow={flow}
      definition={definition}
      selected={picked}
      onSelect={onPick}
    />
  );
}

/** A branch's title with whether the run took it, where it is known. */
function useTaken() {
  const { t } = useTranslation();
  return (title: string, taken: boolean | undefined) =>
    taken === undefined
      ? title
      : t(taken ? 'workflows.run.branchTaken' : 'workflows.run.branchNotTaken', { branch: title });
}

/** A list of steps in reading order, each with the lists it holds. */
function Steps({
  list,
  depth,
  labelledBy,
  ...shown
}: Shown & { list: Path; depth: number; labelledBy?: string }) {
  const nodes = (at(shown.definition, list) as WorkflowNode[] | undefined) ?? [];
  if (nodes.length === 0) return null;
  return (
    <ol className="workflow-steps" aria-labelledby={labelledBy}>
      {nodes.map((node, i) => (
        <Step key={i} {...shown} node={node} path={[...list, i]} depth={depth} />
      ))}
    </ol>
  );
}

function Step({
  node,
  path,
  depth,
  ...shown
}: Shown & { node: WorkflowNode; path: Path; depth: number }) {
  const { run, definition, kinds } = shown;
  const title = useListTitle(kinds);
  const taken = useTaken();
  const ref = useRef<HTMLLIElement>(null);
  const picked = shown.picked !== undefined && samePath(shown.picked, path);
  useEffect(() => {
    if (picked) ref.current?.scrollIntoView({ block: 'nearest' });
  }, [picked]);
  return (
    <li ref={ref} data-selected={picked || undefined} aria-current={picked ? 'step' : undefined}>
      <Stack gap={8}>
        <StepRow
          stepId={typeof node.id === 'string' ? node.id : String(Number(path[path.length - 1]) + 1)}
          kind={node.kind}
          run={run}
          step={reached(run, path)}
          passed={passedBy(run, definition, path)}
        />
        {stepListsOf(node, path, kinds).map((l) => {
          const name = taken(title(node, l.field, l.branch), branchTaken(run, definition, l.list));
          return (
            <section key={l.list.join('/')} className="workflow-editor-branch" aria-label={name}>
              <Heading level={4 + depth}>{name}</Heading>
              <Steps {...shown} list={l.list} depth={depth + 1} />
            </section>
          );
        })}
      </Stack>
    </li>
  );
}

/** The steps a run reached, in the order they started: what is left to
 * show when the version it ran cannot be read. */
export function ReachedSteps({ run, labelledBy }: { run: WorkflowRun; labelledBy: string }) {
  return (
    <ol className="workflow-steps" aria-labelledby={labelledBy}>
      {run.steps.map((s) => (
        <li key={s.path}>
          <StepRow stepId={s.stepId} kind={s.kind} run={run} step={s} />
        </li>
      ))}
    </ol>
  );
}

/** A step: its id and kind, its state, when it ran, why it failed and the
 * message it posted. */
function StepRow({
  stepId,
  kind,
  run,
  step,
  passed = false,
}: {
  stepId: string;
  kind: string;
  run: WorkflowRun;
  step: ReachedStep | undefined;
  /** Whether the run can no longer reach a step it did not. */
  passed?: boolean;
}) {
  const { t } = useTranslation();
  const label = useKindLabel();
  const when = useListTime();
  const reason = useReason();
  const detail = [
    label('step', kind),
    step ? when(step.startedAt) : '',
    step?.error ? reason(step.error) : '',
  ].filter(Boolean);
  return (
    <RecordCard layout="row" heading={false} title={stepId}>
      <RecordStatus>
        {step ? (
          <RunState state={stepState(run, step)} />
        ) : (
          <StatusPill tone="neutral">
            {t(passed ? 'workflows.run.notRun' : 'workflows.run.notYetRun')}
          </StatusPill>
        )}
      </RecordStatus>
      <RecordDetail>{detail.join(' · ')}</RecordDetail>
      {step?.messageId && (
        <RecordActions>
          <Link
            to="/messages/$messageId"
            params={{ messageId: step.messageId }}
            aria-label={t('workflows.run.openMessageOf', { step: stepId })}
          >
            {t('workflows.run.openMessage')}
          </Link>
        </RecordActions>
      )}
    </RecordCard>
  );
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { FlowStepState } from '@data-insights-ai/ui';

import { type Path, type WorkflowNode, at } from '../editor';
import type { Workflow, WorkflowRun } from '../queries';

// Where a run stands in its definition: the run names the steps it
// reached by their JSON pointer (/steps/1/then/0), the definition holds
// them all.

export type Definition = Workflow['definition'];
export type ReachedStep = WorkflowRun['steps'][number];

const pointerOf = (path: Path) => `/${path.join('/')}`;

/** The step at `path` as the run reached it. */
export const reached = (run: WorkflowRun, path: Path): ReachedStep | undefined =>
  run.steps.find((s) => s.path === pointerOf(path));

const entered = (run: WorkflowRun, list: Path) =>
  run.steps.some((s) => s.path.startsWith(`${pointerOf(list)}/`));

/**
 * Whether the run went into a list of a step's that not every run enters,
 * a condition's branch or the steps that recover: undefined for a
 * parallel step's branches, which all start, and while it is not known.
 * An empty branch leaves no step behind, so only a run that went through
 * says that the other one was passed by.
 */
export function branchTaken(
  run: WorkflowRun,
  definition: Definition,
  list: Path,
): boolean | undefined {
  const field = list[list.length - 1];
  if (field === 'steps') return undefined;
  if (entered(run, list)) return true;
  const owner = list.slice(0, -1);
  const node = at(definition, owner) as WorkflowNode;
  const other = field === 'then' ? 'otherwise' : 'then';
  if (field !== 'recover' && node[other] !== undefined && entered(run, [...owner, other]))
    return false;
  const passed = reached(run, owner)?.state === 'succeeded' && run.state === 'succeeded';
  return passed ? false : undefined;
}

/** A step's state as the graph draws it; none for a step the run did not
 * reach. A step that runs while its run waits is what it waits for. */
export function flowState(
  run: WorkflowRun,
  step: ReachedStep | undefined,
): FlowStepState | undefined {
  switch (step?.state) {
    case 'running':
      return run.state === 'waiting' ? 'waiting' : 'running';
    case 'succeeded':
      return 'done';
    case 'failed':
      return 'failed';
    case 'skipped':
      return 'skipped';
    default:
      return undefined;
  }
}

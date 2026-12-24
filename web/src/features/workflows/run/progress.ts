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

/** Whether the run reached a step after the one at `path` in its list. */
const wentOn = (run: WorkflowRun, path: Path) =>
  run.steps.some((s) => {
    const list = `${pointerOf(path.slice(0, -1))}/`;
    return (
      s.path.startsWith(list) &&
      Number(s.path.slice(list.length).split('/')[0]) > Number(path[path.length - 1])
    );
  });

/** The step that holds the list a step is in; none for the workflow's own
 * list. A parallel step's list is a branch's (branches/0/steps). */
function holderOf(path: Path): { step: Path; branch: boolean } | undefined {
  if (path.length <= 2) return undefined;
  const branch = path[path.length - 2] === 'steps';
  return { step: path.slice(0, branch ? -4 : -2), branch };
}

/** Whether the run is through with the step at `path`: it went on after
 * it, or after a step around it, or ended well. A join that does not wait
 * for all its branches cuts the others off, so what comes after it says
 * nothing about a step inside. */
function wentPast(run: WorkflowRun, definition: Definition, path: Path): boolean {
  if (wentOn(run, path)) return true;
  const holder = holderOf(path);
  if (!holder) return run.state === 'succeeded';
  const { join } = at(definition, holder.step) as WorkflowNode;
  if (holder.branch && join !== undefined && join !== 'all') return false;
  return wentPast(run, definition, holder.step);
}

/** Whether the step at `path` ended without going into a list of its own,
 * though nothing after it says so: a run waits only once every step it
 * can go to has started. Not where a join around the step may have cut it
 * off before it went on. */
function restsAfter(run: WorkflowRun, path: Path): boolean {
  if (run.state !== 'waiting' || reached(run, path)?.state !== 'succeeded') return false;
  for (let h = holderOf(path); h; h = holderOf(h.step))
    if (h.branch && reached(run, h.step)?.state !== 'running') return false;
  return true;
}

/**
 * Whether the run went into a list of a step's that not every run enters,
 * a condition's branch or the steps that recover: undefined for a
 * parallel step's branches, which all start, and a repeat step's round, and while it is not known.
 * A condition without the branch it would take leaves no step behind, so
 * the other one was passed by once the run is past the condition.
 */
export function branchTaken(
  run: WorkflowRun,
  definition: Definition,
  list: Path,
): boolean | undefined {
  const field = list[list.length - 1];
  if (field === 'steps' || field === 'do') return undefined;
  if (entered(run, list)) return true;
  const owner = list.slice(0, -1);
  const other = field === 'then' ? 'otherwise' : 'then';
  if (field !== 'recover' && entered(run, [...owner, other])) return false;
  return restsAfter(run, owner) || wentPast(run, definition, owner) ? false : undefined;
}

/** Whether the run can no longer reach the step at `path`, which it did
 * not: it ended, went on after a step around it, or passed its list by. */
export function passedBy(run: WorkflowRun, definition: Definition, path: Path): boolean {
  if (run.endedAt !== undefined || wentOn(run, path)) return true;
  const holder = holderOf(path);
  if (!holder) return false;
  return (
    branchTaken(run, definition, path.slice(0, -1)) === false ||
    passedBy(run, definition, holder.step)
  );
}

/** A step's state as a run shows it. One that runs while its run waits is
 * what it waits for; one still open when its run ended stopped with it,
 * as the server settles the ones that left a form open: skipped when the
 * run was canceled, else failed. */
export function stepState(run: WorkflowRun, step: ReachedStep): string {
  if (step.state !== 'running') return step.state;
  if (run.endedAt !== undefined) return run.state === 'canceled' ? 'skipped' : 'failed';
  return run.state === 'waiting' ? 'waiting' : 'running';
}

/** That state as the graph draws it; none for a step the run did not
 * reach. */
export function flowState(
  run: WorkflowRun,
  step: ReachedStep | undefined,
): FlowStepState | undefined {
  const state = step && stepState(run, step);
  switch (state) {
    case 'succeeded':
      return 'done';
    case 'running':
    case 'waiting':
    case 'failed':
    case 'skipped':
      return state;
    default:
      return undefined;
  }
}

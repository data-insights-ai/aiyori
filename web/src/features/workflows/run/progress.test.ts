// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { WorkflowRun } from '../queries';
import { type Definition, branchTaken, flowState, passedBy, reached, stepState } from './progress';

const definition: Definition = {
  trigger: { kind: 'schedule' },
  steps: [
    { id: 'if', kind: 'condition', then: [{ id: 'a', kind: 'post' }] },
    { id: 'all', kind: 'parallel', branches: [{ steps: [{ id: 'b', kind: 'post' }] }] },
  ],
};

const step = (path: string, state: 'running' | 'succeeded' = 'succeeded') => ({
  path,
  stepId: path,
  kind: 'post',
  state,
  startedAt: '2026-12-14T09:00:00Z',
});

const run = (state: WorkflowRun['state'], ...steps: WorkflowRun['steps']): WorkflowRun => ({
  id: 'r',
  workflowId: 'w',
  version: 1,
  state,
  trigger: 'schedule',
  steps,
  createdAt: '2026-12-14T09:00:00Z',
  updatedAt: '2026-12-14T09:00:00Z',
});

const then = ['steps', 0, 'then'];

test('a branch is taken once a step in it ran', () => {
  expect(
    branchTaken(run('running', step('/steps/0'), step('/steps/0/then/0')), definition, then),
  ).toBe(true);
});

test('a branch is passed by once the run is past its condition', () => {
  expect(branchTaken(run('succeeded', step('/steps/0')), definition, then)).toBe(false);
  const later = run('running', step('/steps/0'), step('/steps/1', 'running'));
  expect(branchTaken(later, definition, then)).toBe(false);
  expect(passedBy(later, definition, [...then, 0])).toBe(true);
  expect(passedBy(later, definition, ['steps', 1, 'branches', 0, 'steps', 0])).toBe(false);
  expect(branchTaken(run('canceled', step('/steps/0')), definition, then)).toBeUndefined();
  expect(branchTaken(run('running'), definition, then)).toBeUndefined();
});

test('the branches of a parallel step all start, so none is said to be taken', () => {
  const branch = ['steps', 1, 'branches', 0, 'steps'];
  expect(branchTaken(run('succeeded', step('/steps/1')), definition, branch)).toBeUndefined();
});

test('a branch of a condition a join cut off is not said to be passed by', () => {
  const inside = (join?: string): Definition => ({
    trigger: { kind: 'schedule' },
    steps: [
      {
        id: 'all',
        kind: 'parallel',
        ...(join ? { join } : {}),
        branches: [{ steps: [{ id: 'if', kind: 'condition', then: [{ id: 'a', kind: 'post' }] }] }],
      },
      { id: 'after', kind: 'post' },
    ],
  });
  const list = ['steps', 0, 'branches', 0, 'steps', 0, 'then'];
  const ended = run('succeeded', step('/steps/0/branches/0/steps/0'), step('/steps/1'));
  expect(branchTaken(ended, inside('any'), list)).toBeUndefined();
  expect(branchTaken(ended, inside(), list)).toBe(false);
  // Another branch waits: the condition is through, unless the join came.
  const waits = (all: 'running' | 'succeeded') =>
    run('waiting', step('/steps/0', all), step('/steps/0/branches/0/steps/0'));
  expect(branchTaken(waits('running'), inside('any'), list)).toBe(false);
  expect(branchTaken(waits('succeeded'), inside('any'), list)).toBeUndefined();
  // The run went on, so it no longer reaches the step either way.
  const open = run('running', step('/steps/0/branches/0/steps/0'), step('/steps/1', 'running'));
  expect(passedBy(open, inside('any'), [...list, 0])).toBe(true);
});

test('a step is found by its whole path, not by the start of another', () => {
  expect(reached(run('running', step('/steps/10')), ['steps', 1])).toBeUndefined();
  expect(
    branchTaken(run('running', step('/steps/10/then/0')), definition, ['steps', 1, 'then']),
  ).not.toBe(true);
});

test('a step that runs while its run waits is what it waits for', () => {
  const open = step('/steps/0', 'running');
  expect(flowState(run('waiting', open), open)).toBe('waiting');
  expect(flowState(run('running', open), open)).toBe('running');
  expect(flowState(run('running'), undefined)).toBeUndefined();
});

test('a step still open when its run ended stopped with it', () => {
  const open = step('/steps/0', 'running');
  const canceled = { ...run('canceled', open), endedAt: '2026-12-14T09:01:00Z' };
  expect(stepState(canceled, open)).toBe('skipped');
  expect(flowState(canceled, open)).toBe('skipped');
  // It ran out of time.
  const failed = { ...run('failed', open), endedAt: '2026-12-14T09:01:00Z' };
  expect(stepState(failed, open)).toBe('failed');
});

test('the steps of a round are no branch a run takes or passes by', () => {
  const round: Definition = {
    trigger: { kind: 'schedule' },
    steps: [{ id: 'again', kind: 'repeat', do: [{ id: 'nag', kind: 'post' }] }],
  };
  const waiting = run('waiting', step('/steps/0', 'running'), step('/steps/0/do/0'));
  expect(branchTaken(waiting, round, ['steps', 0, 'do'])).toBeUndefined();
  expect(branchTaken(run('succeeded'), round, ['steps', 0, 'do'])).toBeUndefined();
});

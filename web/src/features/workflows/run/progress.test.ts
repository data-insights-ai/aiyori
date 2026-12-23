// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { WorkflowRun } from '../queries';
import { type Definition, branchTaken, flowState, reached } from './progress';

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

test('a branch passed by is said only when the run went through', () => {
  expect(branchTaken(run('succeeded', step('/steps/0')), definition, then)).toBe(false);
  expect(branchTaken(run('canceled', step('/steps/0')), definition, then)).toBeUndefined();
  expect(branchTaken(run('running'), definition, then)).toBeUndefined();
});

test('the branches of a parallel step all start, so none is said to be taken', () => {
  const branch = ['steps', 1, 'branches', 0, 'steps'];
  expect(branchTaken(run('succeeded', step('/steps/1')), definition, branch)).toBeUndefined();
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

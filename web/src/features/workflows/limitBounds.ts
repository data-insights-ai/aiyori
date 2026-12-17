// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../api/schema.gen';

export type WorkflowLimitName = keyof components['schemas']['WorkflowLimits'];

/** Every limit on workflows in the order the API lists them, as the
 * workspace's policy and a channel's own limits show them. */
export const limitNames: readonly WorkflowLimitName[] = [
  'workflowsPerChannel',
  'runsPerHour',
  'runsAtOnce',
  'failuresBeforePause',
  'runDepth',
  'stepsPerDefinition',
  'branchesPerParallel',
  'minIntervalMinutes',
  'dataPerRun',
];

/** The smallest value of each limit the API takes. */
export const lowestLimits: Record<WorkflowLimitName, number> = {
  workflowsPerChannel: 1,
  runsPerHour: 1,
  runsAtOnce: 1,
  failuresBeforePause: 1,
  runDepth: 0,
  stepsPerDefinition: 1,
  branchesPerParallel: 2,
  minIntervalMinutes: 1,
  dataPerRun: 1024,
};

/** The longest interval a schedule takes, a day in minutes. */
export const longestInterval = 1440;

/** The shortest interval is the one limit that is a floor: a channel or
 * the workspace may only raise it, and its ceiling is the least it takes. */
export const isFloor = (name: WorkflowLimitName) => name === 'minIntervalMinutes';

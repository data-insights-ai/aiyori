// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem, versionStale } from '../../../mocks/problem';

type Policy = components['schemas']['WorkflowPolicy'];
type Limits = components['schemas']['WorkflowLimits'];

// The workspace's policy for workflows in memory: the defaults until a
// change, which must name the version it read. The mock's caller is an
// admin.

const defaultLimits: Limits = {
  workflowsPerChannel: 50,
  runsPerHour: 120,
  runsAtOnce: 10,
  failuresBeforePause: 5,
  runDepth: 3,
  stepsPerDefinition: 100,
  branchesPerParallel: 5,
  minIntervalMinutes: 5,
  dataPerRun: 1 << 20,
};

const ceilings: Limits = {
  workflowsPerChannel: 200,
  runsPerHour: 1000,
  runsAtOnce: 50,
  failuresBeforePause: 20,
  runDepth: 5,
  stepsPerDefinition: 500,
  branchesPerParallel: 20,
  minIntervalMinutes: 1,
  dataPerRun: 8 << 20,
};

const lowest: Limits = {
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

const keys = Object.keys(ceilings) as (keyof Limits)[];

// The shortest interval's ceiling is a floor: no policy goes below it.
const within = (l: Limits) =>
  keys.every((k) =>
    k === 'minIntervalMinutes'
      ? l[k] >= ceilings[k] && l[k] <= 1440
      : l[k] >= lowest[k] && l[k] <= ceilings[k],
  );

const defaults = (): Policy => ({
  version: 0,
  creators: 'managers',
  limits: { ...defaultLimits },
  retentionDays: 0,
  ceilings,
  personWorkflows: true,
  workflowsPerPerson: 50,
});

let policy = defaults();

/** Starts over with the default policy. */
export function resetWorkflowPolicyMock() {
  policy = defaults();
}

/** Another admin changes the policy: a change from the version read
 * before is a conflict. */
export function bumpWorkflowPolicyMock() {
  policy = { ...policy, version: policy.version + 1 };
}

/** An admin allows only these step kinds. */
export function allowWorkflowStepKindsMock(stepKinds: string[]) {
  policy = { ...policy, stepKinds, version: policy.version + 1 };
}

export const workflowPolicyHandlers = [
  http.get('/workflow-policy', ({ response }) => response(200).json(policy)),
  http.put('/workflow-policy', async ({ request, response }) => {
    const body = await request.json();
    if (body.version !== policy.version)
      return response('default').json(versionStale(), { status: 409 });
    const perPerson = body.workflowsPerPerson ?? 50;
    if (!within(body.limits) || perPerson < 1 || perPerson > 1000)
      return response('default').json(problem(422), { status: 422 });
    policy = {
      ...body,
      personWorkflows: body.personWorkflows ?? true,
      workflowsPerPerson: perPerson,
      version: policy.version + 1,
      ceilings,
      updatedAt: new Date().toISOString(),
    };
    return response(200).json(policy);
  }),
];

/** The workspace's period for run data; 0 for none. */
export function mockWorkspaceRetentionDays(): number {
  return policy.retentionDays;
}

/** What the policy allows whoever writes a workflow, as validateWorkflow
 * gives it: who may create, the step kinds and the limits, never the
 * ceilings or who set it. */
export function mockAllowance(): components['schemas']['WorkflowAllowance'] {
  const stored = policy.limits;
  return {
    creators: policy.creators,
    limits: keys.reduce(
      (out, k) => ({
        ...out,
        [k]:
          k === 'minIntervalMinutes'
            ? Math.max(stored[k], ceilings[k])
            : Math.min(stored[k], ceilings[k]),
      }),
      { ...stored },
    ),
    ...(policy.stepKinds ? { stepKinds: [...policy.stepKinds] } : {}),
  };
}

/** Whether people keep workflows of their own, and how many each. */
export function mockPersonPolicy(): { on: boolean; perPerson: number } {
  return { on: policy.personWorkflows, perPerson: policy.workflowsPerPerson };
}

/** An admin lets people keep workflows of their own, or not. */
export function allowPersonWorkflowsMock(on: boolean) {
  policy = { ...policy, personWorkflows: on, version: policy.version + 1 };
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';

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
};

const ceilings: Limits = {
  workflowsPerChannel: 200,
  runsPerHour: 1000,
  runsAtOnce: 50,
  failuresBeforePause: 20,
  runDepth: 5,
};

const defaults = (): Policy => ({
  version: 0,
  creators: 'managers',
  limits: { ...defaultLimits },
  retentionDays: 0,
  ceilings,
});

let policy = defaults();

/** Starts over with the default policy. */
export function resetWorkflowPolicyMock() {
  policy = defaults();
}

const within = (l: Limits) =>
  (Object.keys(ceilings) as (keyof Limits)[]).every(
    (k) => l[k] >= (k === 'runDepth' ? 0 : 1) && l[k] <= ceilings[k],
  );

export const workflowPolicyHandlers = [
  http.get('/workflow-policy', ({ response }) => response(200).json(policy)),
  http.put('/workflow-policy', async ({ request, response }) => {
    const body = await request.json();
    if (body.version !== policy.version)
      return response('default').json(problem(409), { status: 409 });
    if (!within(body.limits)) return response('default').json(problem(422), { status: 422 });
    policy = {
      ...body,
      version: policy.version + 1,
      ceilings,
      updatedAt: new Date().toISOString(),
    };
    return response(200).json(policy);
  }),
];

/** What the policy allows whoever writes a workflow, as validateWorkflow
 * gives it: who may create, the step kinds and the limits, never the
 * ceilings or who set it. */
export function mockAllowance(): components['schemas']['WorkflowAllowance'] {
  return {
    creators: policy.creators,
    limits: (Object.keys(ceilings) as (keyof Limits)[]).reduce(
      (out, k) => ({ ...out, [k]: Math.min(policy.limits[k], ceilings[k]) }),
      { ...policy.limits },
    ),
    ...(policy.stepKinds ? { stepKinds: [...policy.stepKinds] } : {}),
  };
}

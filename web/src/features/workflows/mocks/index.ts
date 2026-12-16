// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workflows' part of the mock server: a channel's workflows and the
// catalog of kinds, their runs and the workspace's policy.
import { resetWorkflowPolicyMock, workflowPolicyHandlers } from './policy';
import { resetWorkflowsMock, workflowRunsHandlers, workflowsHandlers } from './workflows';

export const handlers = [...workflowsHandlers, ...workflowRunsHandlers, ...workflowPolicyHandlers];

/** Resets the state after each test. */
export function reset() {
  resetWorkflowsMock();
  resetWorkflowPolicyMock();
}

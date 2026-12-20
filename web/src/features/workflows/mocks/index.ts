// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workflows' part of the mock server: a channel's workflows and the
// catalog of kinds, their runs, the workspace's policy and a channel's
// own limits.
import { resetAsksMock } from './asks';
import { channelLimitsHandlers, resetChannelLimitsMock } from './limits';
import { resetWorkflowPolicyMock, workflowPolicyHandlers } from './policy';
import { workflowRunsHandlers, workflowRunUseHandlers } from './runs';
import { resetWorkflowsMock } from './workflowState';
import { workflowsHandlers } from './workflows';

export const handlers = [
  ...workflowsHandlers,
  ...workflowRunsHandlers,
  ...workflowRunUseHandlers,
  ...workflowPolicyHandlers,
  ...channelLimitsHandlers,
];

/** Resets the state after each test. */
export function reset() {
  resetWorkflowsMock();
  resetWorkflowPolicyMock();
  resetChannelLimitsMock();
  resetAsksMock();
}

export { addAsk } from './asks';

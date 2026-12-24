// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workflows' part of the mock server: a channel's workflows and the
// catalog of kinds, their runs, the workspace's policy, a channel's own
// limits, what waits for a yes, a channel's upkeep and what a workflow holds for its webhook
// and calls.
import { resetAsksMock } from './asks';
import { resetEndpointsMock, workflowEndpointsHandlers } from './endpoints';
import { channelLimitsHandlers, resetChannelLimitsMock } from './limits';
import { resetWorkflowPolicyMock, workflowPolicyHandlers } from './policy';
import { workflowRunsHandlers, workflowRunUseHandlers } from './runs';
import { resetUpkeepMock, upkeepHandlers } from './upkeep';
import { resetWorkflowsMock } from './workflowState';
import { workflowsHandlers } from './workflows';

export const handlers = [
  ...workflowsHandlers,
  ...workflowRunsHandlers,
  ...workflowRunUseHandlers,
  ...workflowPolicyHandlers,
  ...channelLimitsHandlers,
  ...workflowEndpointsHandlers,
  ...upkeepHandlers,
];

/** Resets the state after each test. */
export function reset() {
  resetWorkflowsMock();
  resetWorkflowPolicyMock();
  resetChannelLimitsMock();
  resetAsksMock();
  resetEndpointsMock();
  resetUpkeepMock();
}

export { addAsk, addCallConfirm } from './asks';

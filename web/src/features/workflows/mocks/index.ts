// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workflows' part of the mock server: a channel's workflows and the
// catalog of kinds, and their runs.
import { resetWorkflowsMock, workflowRunsHandlers, workflowsHandlers } from './workflows';

export const handlers = [...workflowsHandlers, ...workflowRunsHandlers];

/** Resets the state after each test. */
export function reset() {
  resetWorkflowsMock();
}

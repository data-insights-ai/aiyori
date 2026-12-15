// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workflows' part of the mock server: a channel's workflows and the
// catalog of kinds.
import { resetWorkflowsMock, workflowsHandlers } from './workflows';

export const handlers = workflowsHandlers;

/** Resets the state after each test. */
export function reset() {
  resetWorkflowsMock();
}

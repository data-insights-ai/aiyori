// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The workspace's part of the mock server: its settings, internal hosts and kill switches.
import { hostHandlers, resetHostsMock } from './hosts';
import { resetSwitchesMock, switchHandlers } from './switches';
import { resetWorkspaceMock, workspaceHandlers } from './workspace';

export const handlers = [...workspaceHandlers, ...hostHandlers, ...switchHandlers];

/** Resets the state after each test. */
export function reset() {
  resetWorkspaceMock();
  resetHostsMock();
  resetSwitchesMock();
}

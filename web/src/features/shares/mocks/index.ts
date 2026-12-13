// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Shares' part of the mock server: channels shared with other workspaces.
import { resetSharesMock, shareHandlers } from './shares';

export const handlers = shareHandlers;

/** Resets the state after each test. */
export function reset() {
  resetSharesMock();
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Provisioning's part of the mock server: the connections.
import { resetScimMock, scimHandlers } from './scim';

export const handlers = scimHandlers;

/** Resets the state after each test. */
export function reset() {
  resetScimMock();
}

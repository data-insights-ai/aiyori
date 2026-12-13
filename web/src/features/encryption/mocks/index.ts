// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// End-to-end encryption's part of the mock server.
import { resetEncryptionMock } from './encryptionState';
import { groupHandlers } from './groupHandlers';
import { recoveryHandlers } from './groupRecovery';
import { keyHandlers } from './keyHandlers';

export const handlers = [...keyHandlers, ...groupHandlers, ...recoveryHandlers];

/** Resets the state after each test. */
export function reset() {
  resetEncryptionMock();
}

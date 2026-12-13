// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Legal holds' part of the mock server.
import { holdsHandlers, resetHoldsMock } from './holds';

export const handlers = holdsHandlers;

/** Resets the state after each test. */
export function reset() {
  resetHoldsMock();
}

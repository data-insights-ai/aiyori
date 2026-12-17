// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The invocations module's part of the mock server.
import { invocationsHandlers, resetInvocationsMock } from './invocations';

export const handlers = invocationsHandlers;

/** Resets the state after each test. */
export function reset() {
  resetInvocationsMock();
}

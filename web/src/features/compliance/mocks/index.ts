// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Compliance's part of the mock server: retention and privacy.
import { complianceHandlers, resetComplianceMock } from './compliance';

export const handlers = [...complianceHandlers];

/** Resets the state after each test. */
export function reset() {
  resetComplianceMock();
}

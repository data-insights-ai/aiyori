// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Malware scanning's part of the mock server: its settings.
import { resetScanningMock, scanningHandlers } from './scanning';

export const handlers = scanningHandlers;

/** Resets the state after each test. */
export function reset() {
  resetScanningMock();
}

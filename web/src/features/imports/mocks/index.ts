// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Imports' part of the mock server.
import { importHandlers, resetImportsMock } from './imports';

export const handlers = importHandlers;

/** Resets the state after each test. */
export function reset() {
  resetImportsMock();
}

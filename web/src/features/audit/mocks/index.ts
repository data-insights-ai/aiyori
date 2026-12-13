// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The audit log's part of the mock server.
import { auditHandlers, resetRecorded } from './audit';

export const handlers = [...auditHandlers];

export function reset() {
  resetRecorded();
}

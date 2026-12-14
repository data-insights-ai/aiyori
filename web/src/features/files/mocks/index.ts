// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Attachments' part of the mock server: uploads, kept in memory.
import { attachmentHandlers, mockScanUploads } from './attachments';

export const handlers = [...attachmentHandlers];

/** Turns the scanning of uploads off again after each test. */
export function reset() {
  mockScanUploads(false);
}

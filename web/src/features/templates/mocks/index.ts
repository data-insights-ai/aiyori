// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The templates' part of the mock server: the gallery, the check of a
// definition, and previewing, applying and updating a template.
import { appliedHandlers, resetAppliedMock } from './applied';
import { templateHandlers } from './templates';
import { resetUpdatesMock, updateHandlers } from './updates';
import { resetWrittenMock, writtenHandlers } from './written';

export const handlers = [
  ...templateHandlers,
  ...writtenHandlers,
  ...appliedHandlers,
  ...updateHandlers,
];

/** Resets the state after each test. */
export function reset() {
  resetAppliedMock();
  resetUpdatesMock();
  resetWrittenMock();
}

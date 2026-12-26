// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The templates' part of the mock server: the shipped templates, the
// check of a definition, and previewing, applying and updating a template.
import { appliedHandlers, resetAppliedMock } from './applied';
import { templateHandlers } from './templates';
import { resetUpdatesMock, updateHandlers } from './updates';

export const handlers = [...templateHandlers, ...appliedHandlers, ...updateHandlers];

/** Resets the state after each test; the shipped templates never change. */
export function reset() {
  resetAppliedMock();
  resetUpdatesMock();
}

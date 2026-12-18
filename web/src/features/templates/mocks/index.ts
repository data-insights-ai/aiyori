// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The templates' part of the mock server: the shipped templates, the
// check of a definition, and previewing and applying a template.
import { appliedHandlers, resetAppliedMock } from './applied';
import { templateHandlers } from './templates';

export const handlers = [...templateHandlers, ...appliedHandlers];

/** Resets the state after each test; the shipped templates never change. */
export function reset() {
  resetAppliedMock();
}

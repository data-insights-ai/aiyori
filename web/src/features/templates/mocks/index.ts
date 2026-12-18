// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The templates' part of the mock server: the shipped templates and the
// check of a definition.
import { templateHandlers } from './templates';

export const handlers = templateHandlers;

/** Resets the state after each test; the shipped templates never change. */
export function reset() {}

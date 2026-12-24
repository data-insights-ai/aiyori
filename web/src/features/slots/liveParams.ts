// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { LiveBlockParams } from './parts';

const uuid = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;

/** Whether a live block's parameter is an id, as the server's schema reads
 * one. */
export const isId = (value: unknown): value is string =>
  typeof value === 'string' && uuid.test(value);

/** Whether a live block has these parameters at most: the server's schemas
 * are closed, and a commit with another one is refused. */
export const only = (params: LiveBlockParams, names: readonly string[]) =>
  Object.keys(params).every((name) => names.includes(name));

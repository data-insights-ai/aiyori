// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Memory's part of the mock server, with its proposals.
import { memoryHandlers } from './memory';
import './proposals';

export const handlers = [...memoryHandlers];

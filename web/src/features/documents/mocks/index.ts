// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The documents' part of the mock server.
import { commentHandlers } from './comments';
import { documentHandlers } from './documents';
import { versionHandlers } from './versions';

export { resetDocuments as reset } from './documents';
export const handlers = [...documentHandlers, ...commentHandlers, ...versionHandlers];

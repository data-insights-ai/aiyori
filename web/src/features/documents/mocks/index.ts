// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The documents' part of the mock server.
import { commentHandlers } from './comments';
import { documentHandlers, resetDocuments } from './documents';
import { editHandlers } from './edits';
import { liveBlockHandlers, resetLiveBlocks } from './liveBlocks';
import { versionHandlers } from './versions';

export const reset = () => {
  resetDocuments();
  resetLiveBlocks();
};
export const handlers = [
  ...documentHandlers,
  ...commentHandlers,
  ...versionHandlers,
  ...editHandlers,
  ...liveBlockHandlers,
];

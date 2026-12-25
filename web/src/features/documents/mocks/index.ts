// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The documents' part of the mock server.
import { channelDocumentHandlers } from './channelDocument';
import { commentHandlers } from './comments';
import { documentHandlers, resetDocuments } from './documents';
import { editHandlers } from './edits';
import { liveBlockHandlers, resetLiveBlocks } from './liveBlocks';
import { resetSealed, sealedHandlers } from './sealed';
import { versionHandlers } from './versions';

export const reset = () => {
  resetDocuments();
  resetSealed();
  resetLiveBlocks();
};
export const handlers = [
  ...documentHandlers,
  ...channelDocumentHandlers,
  ...commentHandlers,
  ...versionHandlers,
  ...editHandlers,
  ...sealedHandlers,
  ...liveBlockHandlers,
];

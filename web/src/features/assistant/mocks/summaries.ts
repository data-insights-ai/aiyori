// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';

// The summaries assistants keep of the caller's direct conversations. The
// mock's assistants answer without compacting, so there are none to list
// and a reset deletes nothing.
export const summaryHandlers = [
  http.get('/channels/{channelId}/summaries', ({ response }) => response(200).json({ items: [] })),
  http.delete('/channels/{channelId}/summaries', ({ response }) => response(204).empty()),
];

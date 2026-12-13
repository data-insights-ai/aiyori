// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { HttpResponse, http } from 'msw';

import { me } from '../features/chat/mocks/chatState';
import { worker } from './browser';
import { mockRealtime } from './realtime';

/** Plays a server of a newer release whose inbox this build cannot read,
 * as v0.1.33's page met v0.1.34's API: from now on /inbox answers an
 * object without its lists, and an event has the page read it again. The
 * handler is msw's own, not the contract's (./http), since the answer is
 * one the contract does not allow. For the browser tests and the dev
 * console (window.mockUnreadableInbox). */
export function mockUnreadableInbox() {
  worker.use(http.get('/api/v1/inbox', () => HttpResponse.json({})));
  mockRealtime.emit(`user:${me()}`, { type: 'notifications.read' });
}

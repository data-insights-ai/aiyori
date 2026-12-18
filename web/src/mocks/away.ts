// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { HttpResponse, http } from 'msw';

import { worker } from './browser';

let away = false;
let installed = false;

/** Plays a network that drops, or a server that restarts behind its
 * proxy: while away, every API call fails as fetch fails when the request
 * is not carried; back, the mocks answer again. The page's realtime
 * connection is played with it (main.tsx, window.mockServerAway). */
export function mockServerAway(now: boolean) {
  away = now;
  if (installed) return;
  installed = true;
  // Ahead of the mocks; when back it answers nothing and they do.
  worker.use(http.all('/api/v1/*', () => (away ? HttpResponse.error() : undefined)));
}

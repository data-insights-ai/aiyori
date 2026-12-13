// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { RealtimeSource } from './contract';

// The page's one source, as a promise: the topics of the signed-in frame
// ask for it at once, while Centrifuge still loads, and each would
// otherwise open a connection of its own that restartRealtime never
// reaches, left open as the previous account.
let current: Promise<RealtimeSource> | undefined;
let started: RealtimeSource | undefined;

/** Sets where events come from: the mock in mock mode and tests, or
 * undefined for Centrifuge, which the first topic then loads. */
export function setRealtimeSource(source: RealtimeSource | undefined) {
  started = source;
  current = source && Promise.resolve(source);
}

/** Reconnects realtime as whoever is signed in now; nothing to do before
 * the first subscription opened a connection. */
export function restartRealtime() {
  started?.restart();
}

export function realtimeSource(): Promise<RealtimeSource> {
  current ??= import('./centrifuge').then(({ centrifugeSource }) => (started = centrifugeSource()));
  return current;
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

const listeners = new Set<() => void>();

/** Tells BallotSender that a ballot waits. */
export function wakeSender() {
  for (const listener of listeners) listener();
}

export function onWake(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

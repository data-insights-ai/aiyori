// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { onlineManager } from '@tanstack/react-query';

import { ProblemError } from './problem';

/** How long work that failed waits before it is tried again, twice as long
 * after each failure, up to a minute; tests set it. */
export const retryWait = { ms: 2000 };
const longest = 60_000;

const waiting = new Set<() => void>();

/** The server is reachable again (realtime/status.ts): what waits for its
 * next try goes on at once. */
export function tryNow() {
  for (const go of [...waiting]) go();
}

/**
 * Runs work the person does not see failing until it succeeds: after a
 * failure that may pass it waits (retryWait), or until the connection is
 * back, and tries again, `tries` times at most. What the server refuses
 * (a 4xx) fails at once.
 */
export async function keepTrying<T>(
  work: () => Promise<T>,
  tries = Number.POSITIVE_INFINITY,
): Promise<T> {
  for (let failures = 0; ; failures++) {
    try {
      return await work();
    } catch (e) {
      const refused = e instanceof ProblemError && e.status < 500;
      if (refused || failures + 1 >= tries) throw e;
      await pause(Math.min(retryWait.ms * 2 ** failures, longest));
    }
  }
}

function pause(ms: number): Promise<void> {
  return new Promise((resolve) => {
    const go = () => {
      clearTimeout(timer);
      stop();
      waiting.delete(go);
      resolve();
    };
    const timer = setTimeout(go, ms);
    const stop = onlineManager.subscribe((online) => {
      if (online) go();
    });
    waiting.add(go);
  });
}

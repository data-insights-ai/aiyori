// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useState } from 'react';

/** The longest a browser's timer waits (2^31 - 1 ms, about 24 days). */
const longestTimer = 2_147_483_647;

/** Whether the instant passed by this browser's clock, turning true at
 * it: the server sends no event when a poll's closesAt passes. */
export function usePassed(at: string | undefined): boolean {
  const when = at === undefined ? Number.POSITIVE_INFINITY : Date.parse(at);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!Number.isFinite(when) || now >= when) return;
    const timer = setTimeout(
      () => {
        setNow(Date.now());
      },
      Math.min(when - now, longestTimer),
    );
    return () => {
      clearTimeout(timer);
    };
  }, [when, now]);
  return now >= when;
}

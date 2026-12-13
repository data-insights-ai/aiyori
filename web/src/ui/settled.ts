// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useState } from 'react';

/** How long typing pauses before a search goes out; none in tests, which
 * would otherwise wait for it. */
const searchDelay = import.meta.env.MODE === 'test' ? 0 : 200;

/** The value once it stopped changing for a moment: what a search field
 * sends to the server. */
export function useSettled(value: string): string {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => {
      setSettled(value);
    }, searchDelay);
    return () => {
      clearTimeout(timer);
    };
  }, [value]);
  return settled;
}

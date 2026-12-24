// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RefObject, useEffect, useRef, useState } from 'react';

/** Whether an element was in view, or nearly, since it was mounted: what a
 * long document shows further down is not loaded until someone gets there. */
export function useSeen<T extends HTMLElement>(): [RefObject<T | null>, boolean] {
  const ref = useRef<T>(null);
  const [seen, setSeen] = useState(typeof IntersectionObserver === 'undefined');
  useEffect(() => {
    if (!ref.current || seen) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) setSeen(true);
      },
      { rootMargin: '25% 0px' },
    );
    observer.observe(ref.current);
    return () => {
      observer.disconnect();
    };
  }, [seen]);
  return [ref, seen];
}

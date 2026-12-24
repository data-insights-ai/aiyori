// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useLayoutEffect, useRef } from 'react';

import { pageId } from './pageFocus';

/** Keeps the page about where it was read when a phone is turned: at a desk
 * the window scrolls it, on a phone its <main> does (styles.css), so the
 * place goes over from one to the other, as a share of the page's height,
 * which changes with the width. */
export function useKeptScroll(phone: boolean) {
  const place = useRef<number | undefined>(undefined);
  useLayoutEffect(() => {
    const main = document.getElementById(pageId);
    if (!main) return;
    const scrolled = phone ? main : document.documentElement;
    if (place.current !== undefined) scrolled.scrollTop = place.current * scrolled.scrollHeight;
    const keep = () => {
      place.current = scrolled.scrollTop / scrolled.scrollHeight;
    };
    const on = phone ? main : window;
    on.addEventListener('scroll', keep, { passive: true });
    return () => {
      on.removeEventListener('scroll', keep);
    };
  }, [phone]);
}

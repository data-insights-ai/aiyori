// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useLayoutEffect, useRef } from 'react';

import { pageId } from './pageFocus';

/** Keeps the page about where it was read when a phone is turned: at a desk
 * the window scrolls it, on a phone its <main> does (styles.css), so the
 * place goes over from one to the other, as a share of the page's height,
 * which changes with the width; the share is taken anew when the content
 * grows or shrinks without a scroll (a list that loads). */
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
    // A phone's <main> keeps its height: what is in it changes size.
    const sizes = new ResizeObserver(keep);
    const observe = () => {
      sizes.disconnect();
      for (const part of [main, ...main.children]) sizes.observe(part);
    };
    observe();
    const parts = new MutationObserver(observe);
    parts.observe(main, { childList: true });
    return () => {
      on.removeEventListener('scroll', keep);
      sizes.disconnect();
      parts.disconnect();
    };
  }, [phone]);
}

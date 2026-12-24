// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useRouterState } from '@tanstack/react-router';
import { useEffect, useRef } from 'react';

/** The id of the frame's <main>, which the design system's skip link leads
 * to. */
export const pageId = 'di-content';

/** Where the focus stays when the page changes: in the page itself (a
 * section's own navigation, a field the page focused), in a dialog, or in a
 * field one types in (the search box, whose text opens the results). */
function staysPut(active: Element | null, main: HTMLElement): boolean {
  if (!active || active === document.body || active === main || !active.isConnected) return false;
  if (main.contains(active)) return true;
  if (active.closest('[role="dialog"], [role="alertdialog"]')) return true;
  return active instanceof HTMLInputElement || active.matches('textarea, [contenteditable="true"]');
}

/** On a desk a new page moves the focus to its heading (or, without one,
 * to the page), as a screen reader expects after a link: the link in the
 * sidebar that opened it would otherwise keep it, and the new page would
 * go unannounced (WCAG 2.4.3). It moves without scrolling, after the page
 * has rendered; a page that placed the focus itself keeps it. */
export function useFocusOnPage() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const previous = useRef<string | undefined>(undefined);
  useEffect(() => {
    const from = previous.current;
    previous.current = path;
    if (from === undefined || from === path) return;
    const frame = requestAnimationFrame(() => {
      const main = document.getElementById(pageId);
      if (!main || staysPut(document.activeElement, main)) return;
      const heading = main.querySelector<HTMLElement>('h1');
      // A heading takes the focus without entering the tab order.
      if (heading && !heading.hasAttribute('tabindex')) heading.tabIndex = -1;
      (heading ?? main).focus({ preventScroll: true });
    });
    return () => {
      cancelAnimationFrame(frame);
    };
  }, [path]);
}

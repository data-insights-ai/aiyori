// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { createContext, useContext, useEffect, useRef } from 'react';

/** Asks for focus on an element of the sidebar once it shows the change
 * just made: a menu item that moved a conversation or a section unmounts
 * with it, and focus would fall to the page (WCAG 2.4.3). */
type Request = (target: string) => void;

const FocusRequest = createContext<Request>(() => undefined);

/** Gives the sidebar's menus the request of usePendingFocus. */
export const SidebarFocus = FocusRequest.Provider;

export const useFocusAfter = () => useContext(FocusRequest);

/** What a request names, as the element's data-sidebar-focus says. */
export const focusTarget = {
  conversation: (channelId: string) => `conversation:${channelId}`,
  sectionMenu: (key: string) => `section-menu:${key}`,
  heading: (key: string) => `heading:${key}`,
};

/** The element a request names: a section's heading is the design
 * system's group label beside that section's menu. */
function find(target: string) {
  const [kind, key = ''] = target.split(/:(.*)/);
  if (kind !== 'heading')
    return document.querySelector(`[data-sidebar-focus="${CSS.escape(target)}"]`);
  const menu = document.querySelector(
    `[data-sidebar-focus="${CSS.escape(focusTarget.sectionMenu(key))}"]`,
  );
  return menu?.closest('.di-sb-group')?.querySelector('.di-sb-group-toggle') ?? null;
}

/** Holds a request and fulfils it in the first render whose `layout` (the
 * sidebar's sections as a key) differs from the one it was asked in: the
 * change shows only once the server answered, and a render before that,
 * the menu closing, still holds the element in its old place, which the
 * change then unmounts. */
export function usePendingFocus(layout: string): Request {
  const pending = useRef<{ target: string; layout: string } | null>(null);
  const current = useRef(layout);
  useEffect(() => {
    current.current = layout;
    const request = pending.current;
    if (request === null || request.layout === layout) return;
    pending.current = null;
    const el = find(request.target);
    if (el instanceof HTMLElement) el.focus();
  });
  return (target) => {
    pending.current = { target, layout: current.current };
  };
}

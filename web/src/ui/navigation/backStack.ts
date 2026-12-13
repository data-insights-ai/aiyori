// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RouterHistory, useRouter } from '@tanstack/react-router';
import type { MouseEvent } from 'react';

// A back arrow goes up one level, as a phone app's: when the entry below
// in the history is the level it leads to, it is that entry (back), so a
// swipe after it does not reopen what it closed; else, as after a deep
// link, it takes the current entry's place. It never adds an entry.

/** The address of each history entry this tab went through, by index. */
let entries: string[] = [];
let followed: RouterHistory | undefined;

/** Notes the address of every entry `history` goes through, for
 * `goUp`; the app's router is followed from its start. */
export function followEntries(history: RouterHistory): () => void {
  followed = history;
  entries = [];
  const note = (push: boolean) => {
    const at = history.location.state.__TSR_index;
    // An entry the router did not number (another script's pushState)
    // leaves the stack unknown: forget it, so no arrow steps back blindly.
    if (!Number.isInteger(at) || at < 0) {
      entries = [];
      return;
    }
    entries[at] = history.location.href;
    // A push drops the entries that were ahead.
    if (push) entries.length = at + 1;
  };
  note(false);
  return history.subscribe(({ action }) => {
    note(action.type === 'PUSH');
  });
}

/** Goes back when the entry below is `href`, and says whether it did. */
export function goUp(history: RouterHistory, href: string): boolean {
  if (history !== followed) return false;
  const below = entries[history.location.state.__TSR_index - 1];
  if (below !== href) return false;
  history.back();
  return true;
}

/** The click of a back arrow that is a link with `replace`: back when the
 * entry below is the link's address, else the link replaces the entry. */
export function useUpClick(): (event: MouseEvent<HTMLAnchorElement>) => void {
  // Outside a router (a component's test) the link goes its own way.
  const router = useRouter({ warn: false }) as { history: RouterHistory } | null;
  return (event) => {
    // A click that opens a new tab or window keeps the link's own way.
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)
      return;
    const href = event.currentTarget.getAttribute('href');
    if (router && href !== null && goUp(router.history, href)) event.preventDefault();
  };
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The element that scrolls around el: a feed, a dialog's body, the page. */
export function frameOf(el: Element): Element {
  for (let p = el.parentElement; p; p = p.parentElement)
    if (/(auto|scroll)/.test(getComputedStyle(p).overflowY)) return p;
  return document.documentElement;
}

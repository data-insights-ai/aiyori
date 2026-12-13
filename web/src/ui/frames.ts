// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** The element that scrolls around el: a feed, a dialog's body, the page. */
export function frameOf(el: Element): Element {
  for (let p = el.parentElement; p; p = p.parentElement)
    if (/(auto|scroll)/.test(getComputedStyle(p).overflowY)) return p;
  return document.documentElement;
}

/** Scrolls el's frame so el's top sits at the frame's top, under the
 * conversation's header, and the field in it to its first line. Only the
 * frame moves, not the page around it, which iOS keeps over the keyboard. */
export function toStart(el: Element, field: Element) {
  const frame = frameOf(el);
  const top = frame === document.documentElement ? 0 : frame.getBoundingClientRect().top;
  frame.scrollTop += el.getBoundingClientRect().top - top;
  field.scrollTop = 0;
}

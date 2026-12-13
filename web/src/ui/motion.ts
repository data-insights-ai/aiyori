// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type RefCallback, useCallback, useEffect, useState } from 'react';

import { useMedia } from './media';

// Moving images start still (WCAG 2.2.2): a GIF plays on its toggle, an
// animated emoji or a picker's preview while hovered or focused, and
// nothing moves for readers who ask for reduced motion.

/** Whether the reader asks for reduced motion. */
export function useReducedMotion(): boolean {
  return useMedia('(prefers-reduced-motion: reduce)');
}

/**
 * Whether an element, or the button or link it sits in, is hovered or
 * focused: an emoji in a reaction plays while its button has focus.
 */
export function useHoverOrFocus<T extends HTMLElement>(): [RefCallback<T>, boolean] {
  const [element, setElement] = useState<T | null>(null);
  const [active, setActive] = useState(false);
  const ref = useCallback((el: T | null) => {
    setElement(el);
  }, []);
  useEffect(() => {
    const target: HTMLElement | null = element?.closest<HTMLElement>('button, a') ?? element;
    if (target === null) return;
    const on = () => {
      setActive(true);
    };
    const off = () => {
      setActive(false);
    };
    const events: [string, () => void][] = [
      ['mouseenter', on],
      ['mouseleave', off],
      ['focus', on],
      ['blur', off],
    ];
    for (const [name, handler] of events) target.addEventListener(name, handler);
    return () => {
      for (const [name, handler] of events) target.removeEventListener(name, handler);
    };
  }, [element]);
  return [ref, active];
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect, useRef } from 'react';

// The guards of the design system's useShortcut, for the sidebar's
// shortcuts with a modifier, which it does not take.

const buttonLike = new Set(['radio', 'checkbox', 'button', 'submit', 'reset', 'range', 'color']);

/** Whether arrow keys on target move a caret, a selection or a choice:
 * a text field, the composer, a select, a combobox. */
export function typingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  if (target.isContentEditable) return true;
  if (target.closest('textarea, select, [role="combobox"], [role="textbox"]')) return true;
  const input = target.closest('input');
  return input !== null && !buttonLike.has(input.type);
}

/** Whether a modal is open, the quick switcher too: a shortcut never
 * acts behind one. */
export function modalOpen(): boolean {
  return document.querySelector('dialog[open], [aria-modal="true"]:not(dialog)') !== null;
}

/** Whether the event is Ctrl or ⌘ with `key`. A letter is pressed without
 * Shift; a sign takes Shift where the layout needs it ("/" is Shift+7 on
 * a German or Spanish keyboard). */
export function modKey(key: string, event: KeyboardEvent): boolean {
  if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== key) return false;
  return !/^[a-z]$/.test(key) || !event.shiftKey;
}

/** Ctrl or ⌘ with `key` runs `action` from anywhere, a text field too,
 * but not on top of a modal: the quick switcher (K), the shortcuts (/). */
export function useModShortcut(key: string, action: () => void) {
  const latest = useRef(action);
  useEffect(() => {
    latest.current = action;
  });
  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (!modKey(key, event) || event.altKey || event.defaultPrevented || modalOpen()) return;
      event.preventDefault();
      latest.current();
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
    };
  }, [key]);
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

/** While `on`, stops on Escape in the message field and when the field
 * loses the focus, unless to the pressed button of its own form (the
 * press then stops it); a window that loses the focus stops it too.
 * `stop` keeps its identity (useCallback). */
export function useStopWhenLeft(fieldId: string, on: boolean, stop: () => void) {
  useEffect(() => {
    const field = document.getElementById(fieldId);
    if (!on || !field) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopPropagation();
      stop();
    };
    const onLeave = (event: FocusEvent) => {
      const to = event.relatedTarget;
      const toggle =
        to instanceof HTMLElement &&
        to.getAttribute('aria-pressed') === 'true' &&
        to.closest('form') === field.closest('form');
      if (!toggle) stop();
    };
    field.addEventListener('keydown', onKey, true);
    field.addEventListener('focusout', onLeave);
    return () => {
      field.removeEventListener('keydown', onKey, true);
      field.removeEventListener('focusout', onLeave);
    };
  }, [fieldId, on, stop]);
}

/** The spoken language for the UI's: the browser's own variant when it is
 * of that language (de-AT), else the language alone. */
export function spokenLanguage(ui: string): { tag: string; code: string } {
  const code = ui.slice(0, 2).toLowerCase();
  const own = navigator.language;
  return { tag: own.toLowerCase().startsWith(code) ? own : code, code };
}

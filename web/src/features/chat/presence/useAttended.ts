// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useSyncExternalStore } from 'react';

function subscribe(listener: () => void) {
  window.addEventListener('focus', listener);
  window.addEventListener('blur', listener);
  document.addEventListener('visibilitychange', listener);
  return () => {
    window.removeEventListener('focus', listener);
    window.removeEventListener('blur', listener);
    document.removeEventListener('visibilitychange', listener);
  };
}

const attended = () => document.visibilityState === 'visible' && document.hasFocus();

/** Whether the person has this window in front of them, as useActivity
 * tells the server: visible and with the focus. What arrives in a window
 * behind others or a tab in the background is not read yet. */
export function useAttended(): boolean {
  return useSyncExternalStore(subscribe, attended);
}

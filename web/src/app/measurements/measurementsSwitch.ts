// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { toast } from '@data-insights-ai/ui';
import { useRef, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';

/** Where this device keeps whether the measurements show. */
const key = 'aiyori.screenMeasurements';
/** How many taps on the version line turn them on or off, and how long
 * apart they may be (ms). */
const needed = 5;
const apart = 600;

const listeners = new Set<() => void>();

function read(): boolean {
  try {
    return localStorage.getItem(key) === 'on';
  } catch {
    return false;
  }
}

/** Turns the measurements on or off on this device; returns the new state. */
export function toggleMeasurements(): boolean {
  const on = !read();
  try {
    if (on) localStorage.setItem(key, 'on');
    else localStorage.removeItem(key);
  } catch {
    // A private window keeps nothing: they stay off.
  }
  for (const changed of listeners) changed();
  return read();
}

/** Whether the screen measurements show on this device. */
export function useMeasurementsOn(): boolean {
  return useSyncExternalStore((changed) => {
    listeners.add(changed);
    return () => {
      listeners.delete(changed);
    };
  }, read);
}

/** Five taps in a row on the version line turn the screen measurements on
 * or off, which a toast says: the click handler for the line, which stays
 * plain text for everyone else. */
export function useTapsToMeasure() {
  const { t } = useTranslation();
  const taps = useRef({ count: 0, last: 0 });
  return () => {
    const now = Date.now();
    const seen = taps.current;
    seen.count = now - seen.last <= apart ? seen.count + 1 : 1;
    seen.last = now;
    if (seen.count < needed) return;
    seen.count = 0;
    toast({ title: t(toggleMeasurements() ? 'app.measurements.on' : 'app.measurements.off') });
  };
}

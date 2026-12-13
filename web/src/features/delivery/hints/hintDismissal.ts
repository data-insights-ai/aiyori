// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Whether one of delivery's hints was put away on this device: the one to
// add Aiyori to the Home Screen and the one to turn on push here. "Not now"
// for 14 days, "Do not show again" for good. A convenience only: without
// storage a hint comes back at the next start.

const snoozeMs = 14 * 24 * 60 * 60 * 1000;

/** Which hint. */
export type Hint = 'homeScreen' | 'push';

/** How the hint was put away. */
export type Dismissal = 'later' | 'never';

const keyOf = (hint: Hint) => `aiyori.${hint}Hint`;

/** Whether the hint stays hidden at `now`. */
export function hintDismissed(hint: Hint, now = Date.now()): boolean {
  try {
    const raw = localStorage.getItem(keyOf(hint));
    if (raw === null) return false;
    return raw === 'never' || now < Number(raw);
  } catch {
    return false;
  }
}

/** Puts the hint away, for 14 days or for good. */
export function dismissHint(hint: Hint, how: Dismissal, now = Date.now()) {
  try {
    localStorage.setItem(keyOf(hint), how === 'never' ? 'never' : String(now + snoozeMs));
  } catch {
    // Without storage the hint is hidden until the next start only.
  }
}

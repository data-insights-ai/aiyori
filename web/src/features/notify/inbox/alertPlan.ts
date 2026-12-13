// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How the open tab alerts, decided in one place for every alert that
// passed mute, do not disturb and the level, and the sound it plays.

/** What the tab knows when an alert comes. */
export interface AlertState {
  /** The window has the focus (document.hasFocus). */
  focused: boolean;
  /** The alert's conversation is open here and scrolled to its newest
   * message (readsNewest). */
  atNewest: boolean;
  /** Push reaches this browser and brings the same alert. */
  pushed: boolean;
  /** This browser shows a push without sound (pushShowsSilently). */
  pushSilent: boolean;
  /** The person allowed browser notifications. */
  permitted: boolean;
  /** The person's sound setting. */
  sound: boolean;
}

/** How it alerts: a toast in the page, a browser notification from the
 * tab, and the tab's own sound. */
export interface AlertPlan {
  toast: boolean;
  browser: boolean;
  chime: boolean;
}

/** As Slack and WhatsApp Web do: with the window's focus a toast, and
 * nothing when the conversation is open at its newest message. Without the
 * focus, even while the window is visible behind others, a browser
 * notification, left to push where push reaches this browser (the server no
 * longer holds it back once the window lost the focus), or a toast for when
 * the person comes back while the browser may show none. The tab plays the
 * sound of its own alerts itself (its notification is silent), as Slack's
 * and Teams' web apps do; of an alert push shows, only where the browser
 * shows push silently (Chrome on macOS), since elsewhere the push sounds
 * and a chime would sound twice. */
export function planAlert(s: AlertState): AlertPlan {
  if (s.focused) return { toast: !s.atNewest, browser: false, chime: false };
  return {
    toast: !s.pushed && !s.permitted,
    browser: !s.pushed && s.permitted,
    chime: s.sound && (!s.pushed || s.pushSilent),
  };
}

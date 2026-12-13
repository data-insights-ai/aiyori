// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

import { api } from '../../../api/client';

/** The shortest time between two reports of input; the server keeps a
 * person online for five minutes after one and lets web push wait for
 * two. */
const activityInterval = 60_000;

/** Tells the server whether the person uses Aiyori in this window, as
 * Slack and WhatsApp Web decide it: only a window with the focus counts.
 * It reports on typing and clicking in a focused window at most once a
 * minute and when the window gets the focus; losing the focus (not to a
 * frame inside the page), going to the background or closing ends it at
 * once (keepalive sends it even as the page closes), so a window behind
 * other windows holds back no push to the person's phone (presence's
 * Attending). It follows what the person
 * does; it never asks on a timer. Of two windows, the one that loses the
 * focus may report after the one that gets it, so the first input after
 * either change reports at once and sets that right. */
export function useActivity() {
  useEffect(() => {
    let last = 0;
    const report = (focused: boolean) => {
      void api
        .POST('/presence/activity', { body: { focused }, keepalive: !focused })
        .catch(() => undefined);
    };
    const input = () => {
      if (!document.hasFocus()) return;
      const now = Date.now();
      if (now - last < activityInterval) return;
      last = now;
      report(true);
    };
    const gained = () => {
      last = 0;
      input();
    };
    const lost = () => {
      last = 0;
      report(false);
    };
    // Focus that moves into a frame of the page (an embed, a preview)
    // blurs the window too, while the document keeps the focus: only once
    // the blur has settled does the window tell whether it lost it.
    let settling: ReturnType<typeof setTimeout> | undefined;
    const blurred = () => {
      clearTimeout(settling);
      settling = setTimeout(() => {
        if (!document.hasFocus()) lost();
      }, 0);
    };
    const visibility = () => {
      if (document.visibilityState === 'visible') gained();
      else lost();
    };
    input();
    const events = ['keydown', 'pointerdown'] as const;
    for (const name of events) document.addEventListener(name, input, { passive: true });
    document.addEventListener('visibilitychange', visibility);
    window.addEventListener('focus', gained);
    window.addEventListener('blur', blurred);
    window.addEventListener('pagehide', lost);
    return () => {
      for (const name of events) document.removeEventListener(name, input);
      document.removeEventListener('visibilitychange', visibility);
      window.removeEventListener('focus', gained);
      clearTimeout(settling);
      window.removeEventListener('blur', blurred);
      window.removeEventListener('pagehide', lost);
    };
  }, []);
}

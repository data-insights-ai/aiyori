// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useSyncExternalStore } from 'react';

// The layouts the app follows of the reader's window, by the same media
// queries as styles.css.

/** Whether a media query matches; follows a change. */
export function useMedia(media: string): boolean {
  return useSyncExternalStore(
    (changed) => {
      const query = window.matchMedia(media);
      query.addEventListener('change', changed);
      return () => {
        query.removeEventListener('change', changed);
      };
    },
    () => window.matchMedia(media).matches,
  );
}

/** A touch screen or a narrow window, where the composer is the compact
 * one; styles.css uses the same query. */
export function useTouchLayout(): boolean {
  return useMedia('(pointer: coarse), (max-width: 720px)');
}

/** A phone-sized window, where the conversation list is the start page and
 * a conversation fills the screen; styles.css uses the same width. */
export function usePhoneLayout(): boolean {
  return useMedia('(max-width: 720px)');
}

/** A window too narrow for a thread beside its channel, where the thread
 * lies over the channel; styles.css uses the same width. */
export function useThreadOverChannel(): boolean {
  return useMedia('(max-width: 1099px)');
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useEffect } from 'react';

/** The conversation open in this tab and whether its feed shows the newest
 * message; read when an alert comes, never rendered. */
let open: { channelId: string; atNewest: boolean } | undefined;

/** Records that the feed of `channelId` is open, and whether it is at the
 * newest message, while it is mounted; nothing for a feed of no
 * conversation (a thread). */
export function useReadingNewest(channelId: string | undefined, atNewest: boolean) {
  useEffect(() => {
    if (channelId === undefined) return;
    open = { channelId, atNewest };
    return () => {
      if (open?.channelId === channelId) open = undefined;
    };
  }, [channelId, atNewest]);
}

/** The conversation is open in this tab and scrolled to its newest
 * message: what arrives there is in view, so it alerts nothing. */
export function readsNewest(channelId: string | undefined): boolean {
  return channelId !== undefined && open?.channelId === channelId && open.atNewest;
}

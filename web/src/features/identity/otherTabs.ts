// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';

import { identityKeys } from './queries';
import { endAccount } from './accountTime';

/** The tabs of this browser share its session, and tell each other here
 * who is signed in. */
const channel = 'aiyori-account';

/**
 * Tells the browser's other tabs that `userId` is signed in, and hears it
 * from them until it is stopped: once they name someone else, this tab's
 * requests go out as that person already, so its account's work ends at
 * once and the page asks the server who is signed in.
 */
function agreeWithTabs(client: QueryClient, userId: string): () => void {
  if (typeof BroadcastChannel === 'undefined') return () => undefined;
  const tabs = new BroadcastChannel(channel);
  tabs.onmessage = (event: MessageEvent<unknown>) => {
    if (event.data === userId) return;
    endAccount();
    void client.resetQueries({ queryKey: identityKeys.me, exact: true });
  };
  tabs.postMessage(userId);
  return () => {
    tabs.close();
  };
}

/** agreeWithTabs while a page shows `userId`; undefined for nobody. */
export function useAgreeWithTabs(userId: string | undefined) {
  const client = useQueryClient();
  useEffect(
    () => (userId === undefined ? undefined : agreeWithTabs(client, userId)),
    [client, userId],
  );
}

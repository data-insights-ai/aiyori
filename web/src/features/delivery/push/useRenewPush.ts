// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type QueryClient, useQueryClient } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import { useEffect } from 'react';

import { isLocalPath, openMessage, subscriptionMessage } from '../../../worker/rules';
import { notifyKeys } from '../../notify';
import { deliveryOptions, removeSubscriptionOf, renewStored, saveSubscription } from '../delivery';
import {
  browserSubscription,
  moveOffPushScope,
  pushSupported,
  type BrowserSubscription,
  unsubscribeBrowser,
} from '../browserPush';

/** At a start, a subscription the server still stores is renewed and one
 * it dropped is ended here too: saved again, a dead endpoint would come
 * back, and a browser the person removed would return. After the browser
 * changed the subscription (fresh), the new one is saved. */
async function renewThis(sub: BrowserSubscription, fresh: boolean): Promise<void> {
  if (fresh) {
    await saveSubscription(sub);
    return;
  }
  if (!(await renewStored(sub))) await unsubscribeBrowser();
}

/** Renews this browser's subscription, moving one of the earlier push
 * worker first, and refreshes what the page knows of the subscriptions. */
function renew(queryClient: QueryClient, fresh: boolean) {
  void moveOffPushScope({
    publicKey: async () => (await queryClient.query(deliveryOptions)).publicKey,
    save: saveSubscription,
    remove: removeSubscriptionOf,
  })
    .then(async (moved) => (moved ? undefined : browserSubscription()))
    .then((sub) => (sub ? renewThis(sub, fresh) : undefined))
    .catch(() => undefined) // the next start tries again
    .finally(() => void queryClient.invalidateQueries({ queryKey: notifyKeys.subscriptions }));
}

/** Renews this browser's push subscription once per start and saves the
 * new one whenever the browser changes it (the app worker says so), so the
 * server keeps it (it deletes one not renewed for 90 days) and learns a
 * new endpoint; and shows the page of an alert the person opened, which
 * the app worker names. */
export function useRenewPush() {
  const router = useRouter();
  const queryClient = useQueryClient();
  useEffect(() => {
    renew(queryClient, false);
  }, [queryClient]);
  useEffect(() => {
    if (!pushSupported()) return;
    const listen = (event: MessageEvent<unknown>) => {
      const data = event.data as { type?: unknown; url?: unknown } | null;
      if (data?.type === subscriptionMessage) renew(queryClient, true);
      if (data?.type === openMessage && isLocalPath(data.url)) router.history.push(data.url);
    };
    navigator.serviceWorker.addEventListener('message', listen);
    return () => {
      navigator.serviceWorker.removeEventListener('message', listen);
    };
  }, [router, queryClient]);
}

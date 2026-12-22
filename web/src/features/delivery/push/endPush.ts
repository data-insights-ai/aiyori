// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { SignOutStep } from '../../identity';
import { browserSubscription, unsubscribeBrowser } from '../browserPush';
import { removeAllSubscriptions, removeSubscriptionOf, saveSubscription } from '../delivery';

/** Ends web push as the person signs out, so a browser they leave no
 * longer shows who wrote to them: the server deletes this browser's
 * subscription, or with everywhere all of theirs, and the browser
 * unsubscribes once they are signed out, also when the server could not
 * be asked: its push service then refuses the next push. A sign-out that
 * fails stores this browser again. */
export async function endPush(everywhere: boolean): Promise<SignOutStep> {
  const sub = await browserSubscription();
  await (everywhere ? removeAllSubscriptions() : sub && removeSubscriptionOf(sub.endpoint))?.catch(
    () => undefined,
  );
  return {
    signedOut: () => (sub ? unsubscribeBrowser() : Promise.resolve()),
    stillSignedIn: () => (sub ? saveSubscription(sub) : Promise.resolve()),
  };
}

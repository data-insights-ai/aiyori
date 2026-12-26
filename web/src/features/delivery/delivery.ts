// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { queryOptions, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { api } from '../../api/client';
import { fail, ProblemError } from '../../api/problem';
import type { components } from '../../api/schema.gen';
import { notifyKeys, useSettingsMutation } from '../notify';
import { browserSubscription, subscribeBrowser, unsubscribeBrowser } from './browserPush';

/** What the server offers: web push with its key, and mail. */
export const deliveryOptions = queryOptions({
  queryKey: notifyKeys.delivery,
  staleTime: Infinity, // the operator's configuration; a release restarts the app
  queryFn: async () => {
    const { data, error, response } = await api.GET('/notifications/delivery');
    if (error) fail(error, response);
    return data;
  },
});

export function useDeliveryOptions() {
  return useQuery(deliveryOptions);
}

async function listSubscriptions() {
  const { data, error, response } = await api.GET('/me/push-subscriptions');
  if (error) fail(error, response);
  return data.items;
}

/** A browser that receives push, as the server stores it. */
export type StoredSubscription = components['schemas']['PushSubscription'];
type MissedMail = components['schemas']['MissedMail'];

const subscriptionsQuery = queryOptions({
  queryKey: notifyKeys.subscriptions,
  queryFn: listSubscriptions,
});

export function useSubscriptions() {
  return useQuery(subscriptionsQuery);
}

/** This browser's push subscription, if it has one; adding or removing a
 * browser refreshes it with the stored ones. */
const thisBrowserQuery = queryOptions({
  queryKey: [...notifyKeys.subscriptions, 'this'],
  queryFn: browserSubscription,
});

export function useThisBrowser() {
  return useQuery(thisBrowserQuery);
}

/** Whether push reaches this browser: push is on and the server still
 * stores the browser's endpoint. The browser alone is not enough: it keeps
 * a subscription the server deleted (the push service answered 404 or
 * 410, or the person removed this browser elsewhere), and no push comes
 * then. */
export function receivesPush(
  pushOn: boolean,
  endpoint: string | undefined,
  stored: readonly { endpoint: string }[] | undefined,
): boolean {
  return pushOn && endpoint !== undefined && stored?.some((s) => s.endpoint === endpoint) === true;
}

/** receivesPush for this browser, checked again when the window gets focus
 * and when the browser changes the subscription (useRenewPush). A tab in
 * the background leaves its alerts to push then, so the device alerts
 * once. */
export function useReceivesPush(pushOn: boolean): boolean {
  const mine = useQuery({ ...thisBrowserQuery, refetchOnWindowFocus: true });
  const stored = useQuery({ ...subscriptionsQuery, refetchOnWindowFocus: true });
  return receivesPush(pushOn, mine.data?.endpoint, stored.data);
}

/** Turns push to the caller's browsers on or off. */
export function usePush() {
  return useSettingsMutation(async (on: boolean) => {
    const { data, error, response } = on ? await api.PUT('/me/push') : await api.DELETE('/me/push');
    if (error) fail(error, response);
    return data;
  });
}

/** How long a notification may stay unread while the person uses Aiyori
 * before push sends it to all their browsers. */
export type PushDelay = components['schemas']['PushDelay'];

/** Chooses the push delay. */
export function usePushDelay() {
  return useSettingsMutation(async (delay: PushDelay) => {
    const { data, error, response } = await api.PUT('/me/push/delay', { body: { delay } });
    if (error) fail(error, response);
    return data;
  });
}

/** Sends one test push to each of the caller's browsers now; the answer
 * says how each went, and a browser its push service forgot is gone. */
export function useTestPush() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const { data, error, response } = await api.POST('/me/push/test');
      if (error) fail(error, response);
      return data.items;
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: notifyKeys.subscriptions }),
  });
}

/** Stores, or renews, this browser's subscription; its worker closes
 * alerts read elsewhere (worker/rules.ts, onlyCloses). */
export async function saveSubscription(sub: { endpoint: string; p256dh: string; auth: string }) {
  const { data, error, response } = await api.POST('/me/push-subscriptions', {
    body: {
      endpoint: sub.endpoint,
      keys: { p256dh: sub.p256dh, auth: sub.auth },
      withdraws: true,
    },
  });
  if (error) fail(error, response);
  return data;
}

async function removeSubscription(subscriptionId: string) {
  const { error, response } = await api.DELETE('/me/push-subscriptions/{subscriptionId}', {
    params: { path: { subscriptionId } },
  });
  if (error) fail(error, response);
}

/** Renews this browser's subscription only while the server still stores
 * it; false when the server dropped it (the push service no longer knew
 * it, or the person removed this browser), which stays dropped. */
export async function renewStored(sub: { endpoint: string; p256dh: string; auth: string }) {
  const stored = (await listSubscriptions()).some((s) => s.endpoint === sub.endpoint);
  if (stored) await saveSubscription(sub);
  return stored;
}

/** Deletes the subscription of an endpoint, if the server keeps one. */
export async function removeSubscriptionOf(endpoint: string) {
  const found = (await listSubscriptions()).find((s) => s.endpoint === endpoint);
  if (found) await removeSubscription(found.id);
}

/** Deletes every subscription the server keeps of the caller. */
export async function removeAllSubscriptions() {
  await Promise.all((await listSubscriptions()).map((s) => removeSubscription(s.id)));
}

export function useRemoveSubscription() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: removeSubscription,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: notifyKeys.subscriptions }),
  });
}

/** Turns the digest on at an hour, or off with null. */
/** The daily digest's hour and the missed mail's interval; with
 * neither, both are off. */
export interface DigestChoice {
  hour: number | undefined;
  missed: MissedMail;
}

export function useDigest() {
  return useSettingsMutation(async ({ hour, missed }: DigestChoice) => {
    const body = {
      ...(hour === undefined ? {} : { hour }),
      ...(missed === 'off' ? {} : { missed }),
    };
    const { data, error, response } =
      hour === undefined && missed === 'off'
        ? await api.DELETE('/me/digest')
        : await api.PUT('/me/digest', { body });
    if (error) fail(error, response);
    return data;
  });
}

export function useConfirmDigest() {
  return useSettingsMutation(async (token: string) => {
    const { data, error, response } = await api.POST('/me/digest/confirm', { body: { token } });
    if (error) fail(error, response);
    return data;
  });
}

/** Subscribes this browser and stores it; null when notifications are
 * not allowed. An endpoint another account still holds (someone else used
 * this browser) is refused, so the browser subscribes afresh. */
export function useAddThisBrowser(publicKey: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const sub = await subscribeBrowser(publicKey);
      if (!sub) return null;
      try {
        return await saveSubscription(sub);
      } catch (error) {
        if (!(error instanceof ProblemError) || error.status !== 409) throw error;
        await unsubscribeBrowser();
        const fresh = await subscribeBrowser(publicKey);
        return fresh ? saveSubscription(fresh) : null;
      }
    },
    onSuccess: () => queryClient.invalidateQueries({ queryKey: notifyKeys.subscriptions }),
  });
}

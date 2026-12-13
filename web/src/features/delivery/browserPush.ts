// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { appRegistration, appWorkerEnabled } from '../../worker/register';

// This browser's side of web push: the subscription of the app worker
// (src/worker/worker.ts), which shows a push and opens its page.

export function pushSupported(): boolean {
  return (
    appWorkerEnabled() &&
    typeof window !== 'undefined' &&
    'PushManager' in window &&
    typeof Notification !== 'undefined'
  );
}

function keyBytes(base64url: string): Uint8Array<ArrayBuffer> {
  const base64 = base64url.replace(/-/g, '+').replace(/_/g, '/');
  const raw = atob(base64 + '='.repeat((4 - (base64.length % 4)) % 4));
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

export interface BrowserSubscription {
  endpoint: string;
  p256dh: string;
  auth: string;
}

function asBrowser(sub: PushSubscription): BrowserSubscription {
  const json = sub.toJSON();
  return { endpoint: sub.endpoint, p256dh: json.keys?.p256dh ?? '', auth: json.keys?.auth ?? '' };
}

/** The app worker's registration once its worker is active. */
async function ready(): Promise<ServiceWorkerRegistration> {
  await appRegistration();
  return navigator.serviceWorker.ready;
}

/** Asks for permission and subscribes this browser to the server's key;
 * null when the person does not allow notifications. */
export async function subscribeBrowser(publicKey: string): Promise<BrowserSubscription | null> {
  if ((await Notification.requestPermission()) !== 'granted') return null;
  const registration = await ready();
  const sub = await registration.pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: keyBytes(publicKey),
  });
  return asBrowser(sub);
}

/** Ends this browser's subscription, so that adding the browser again
 * subscribes afresh rather than handing back one the server dropped. */
export async function unsubscribeBrowser(): Promise<void> {
  const sub = await (await ready()).pushManager.getSubscription();
  await sub?.unsubscribe();
}

/** This browser's subscription, if it has one. */
export async function browserSubscription(): Promise<BrowserSubscription | null> {
  if (!pushSupported()) return null;
  const sub = await (await ready()).pushManager.getSubscription();
  return sub ? asBrowser(sub) : null;
}

/** The server's side of moving a subscription: the key to subscribe to,
 * storing the new subscription, and deleting the old one by its endpoint. */
export interface PushServer {
  publicKey: () => Promise<string | undefined>;
  save: (sub: BrowserSubscription) => Promise<unknown>;
  remove: (endpoint: string) => Promise<unknown>;
}

/** Push had a worker of its own with the scope /push/ before the app
 * worker. A browser that still has one, subscribed and allowing
 * notifications, is subscribed on the app worker, the server stores that
 * and deletes the old endpoint, and only then is the old worker removed: a
 * step that fails leaves it working, and the next start tries again. One
 * without a subscription is just removed. */
export async function moveOffPushScope(server: PushServer): Promise<BrowserSubscription | null> {
  if (!pushSupported()) return null;
  const registrations = await navigator.serviceWorker.getRegistrations();
  const old = registrations.find((r) => new URL(r.scope).pathname === '/push/');
  if (!old) return null;
  const had = await old.pushManager.getSubscription();
  let moved: BrowserSubscription | null = null;
  if (had && Notification.permission === 'granted') {
    const key = await server.publicKey();
    if (!key) return null;
    moved = await subscribeBrowser(key);
    if (!moved) return null;
    await server.save(moved);
    await server.remove(had.endpoint);
  }
  await old.unregister();
  return moved;
}

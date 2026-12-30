// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Aiyori's one service worker, at /sw.js with the scope /. It keeps the
// built app shell for offline starts and shows web push. vite/appShell.ts
// builds it as a classic script and writes the build's file list and
// version in; it fits the app's Content-Security-Policy (default-src 'self').
import {
  alertOptions,
  closeRead,
  onlyCloses,
  openCount,
  readAlerts,
  cacheName,
  localPath,
  openMessage,
  subscriptionMessage,
  pushAlert,
  route,
  shellPath,
  showOpen,
  staleCaches,
  updateMessage,
} from './rules';

/** The build's files (index.html, hashed assets, icons) but those the
 * server answers with the workspace's name and logo (vite/appShell.ts). */
declare const __APP_SHELL__: readonly string[];
/** A hash of that list and index.html: the cache's name. */
declare const __APP_VERSION__: string;

// The parts of the service worker's scope this file uses. The project's
// types are the page's (DOM), so the worker names its own, narrowly.
interface ExtendableEvent extends Event {
  waitUntil(promise: Promise<unknown>): void;
}
interface FetchEvent extends ExtendableEvent {
  readonly request: Request;
  respondWith(response: Promise<Response>): void;
}
interface PushEvent extends ExtendableEvent {
  readonly data: { json(): unknown } | null;
}
interface NotificationEvent extends ExtendableEvent {
  readonly notification: Notification;
}
interface MessageFromPage extends ExtendableEvent {
  readonly data: unknown;
}
interface WindowClient {
  readonly url: string;
  focus(): Promise<WindowClient>;
  postMessage(message: unknown): void;
}
interface WorkerScope {
  readonly registration: ServiceWorkerRegistration;
  readonly location: { readonly origin: string };
  readonly clients: {
    matchAll(options: {
      type: 'window';
      includeUncontrolled: boolean;
    }): Promise<readonly WindowClient[]>;
    openWindow(url: string): Promise<unknown>;
    claim(): Promise<void>;
  };
  skipWaiting(): Promise<void>;
  addEventListener(
    type: 'install' | 'activate' | 'pushsubscriptionchange',
    listener: (event: ExtendableEvent) => void,
  ): void;
  addEventListener(type: 'fetch', listener: (event: FetchEvent) => void): void;
  addEventListener(type: 'push', listener: (event: PushEvent) => void): void;
  addEventListener(type: 'notificationclick', listener: (event: NotificationEvent) => void): void;
  addEventListener(type: 'message', listener: (event: MessageFromPage) => void): void;
}

const worker = self as unknown as WorkerScope;
const current = cacheName(__APP_VERSION__);
const precached = new Set(__APP_SHELL__);

/** Fills this version's cache. A cache this call made and could not fill
 * is deleted, so no empty cache counts as the release before the next one
 * (staleCaches); one that was there already (a release that changed only
 * this worker keeps the version, and another fill may run beside) stays. */
async function precache(): Promise<void> {
  const existed = await caches.has(current);
  const cache = await caches.open(current);
  try {
    // Revalidated, not taken from the HTTP cache: index.html is no-cache.
    await cache.addAll(__APP_SHELL__.map((path) => new Request(path, { cache: 'no-cache' })));
  } catch (error) {
    if (!existed) await caches.delete(current);
    throw error;
  }
}

// A new version takes over as soon as it is installed. It used to wait
// until the page's update notice asked, so nothing switched mid-session;
// but a page that could no longer show the notice (v0.1.33's inbox reading
// v0.1.34's API) kept its old worker, which answered every reload and
// every restart of the installed app with the old build, so the person
// was stuck. Now the next reload or start after this worker is installed
// loads the current release; a page stuck on a worker from before v0.1.35
// is answered once more by that worker while this one installs, so it
// takes a second reload. An open page keeps running the previous
// release: the takeover only offers the reload (the update dialog,
// watchTakeover in register.ts), and the previous release's cache stays
// (staleCaches), so the parts it opens later still find their files. A
// file that is gone all the same reloads the page only while no field
// holds typed text (watchStaleChunks); otherwise the dialog offers it.
worker.addEventListener('install', (event) => {
  event.waitUntil(precache().then(() => worker.skipWaiting()));
});

worker.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) => Promise.all(staleCaches(names, current).map((name) => caches.delete(name))))
      .then(() => worker.clients.claim()),
  );
});

// Pages of builds before v0.1.35 still ask the new version to take over.
worker.addEventListener('message', (event) => {
  const data = event.data as { type?: unknown } | null;
  if (data?.type === updateMessage) event.waitUntil(worker.skipWaiting());
});

worker.addEventListener('fetch', (event) => {
  const kind = route(event.request, worker.location.origin, precached);
  if (kind === 'network') return;
  event.respondWith(kind === 'shell' ? shell(event) : cached(event.request));
});

/** The cached app; from the network while the cache is gone (signing out
 * clears it), which this navigation fills again. */
async function shell(event: FetchEvent): Promise<Response> {
  const hit = await caches.match(shellPath, { cacheName: current, ignoreVary: true });
  if (hit) return hit;
  event.waitUntil(precache().catch(() => undefined));
  return fetch(event.request);
}

// ignoreVary: a module script asks with an Origin the precache did not send,
// and the build files are the same for every request. A file of the
// previous build, which an open page of it still loads, is in its cache.
async function cached(request: Request): Promise<Response> {
  return (
    (await caches.match(request, { cacheName: current, ignoreVary: true })) ??
    (await caches.match(request, { ignoreVary: true })) ??
    fetch(request)
  );
}

/** Shows the push's alert, then closes the ones read elsewhere and sets the
 * icon's number: in this order the browser sees that the push showed
 * something. */
async function pushed(data: unknown): Promise<void> {
  if (!onlyCloses(data)) {
    const alert = pushAlert(data);
    await worker.registration.showNotification(alert.title, alertOptions(alert));
  }
  await closeRead(worker.registration, readAlerts(data));
  const open = openCount(data);
  if (open !== undefined) await showOpen(open);
}

worker.addEventListener('push', (event) => {
  let data: unknown = null;
  try {
    data = event.data?.json() ?? null;
  } catch {
    data = null;
  }
  event.waitUntil(pushed(data));
});

// The browser renewed or dropped the subscription: the open tabs store the
// new one and check again whether push reaches this browser.
worker.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil(
    worker.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((tabs) => {
      for (const tab of tabs) tab.postMessage({ type: subscriptionMessage });
    }),
  );
});

// Opening an alert focuses a tab of Aiyori and has it show the page
// (useRenewPush listens), or opens a tab there.
worker.addEventListener('notificationclick', (event) => {
  event.notification.close();
  const data = event.notification.data as { url?: unknown } | null;
  const target = new URL(localPath(data?.url), worker.location.origin);
  event.waitUntil(
    worker.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((tabs) => {
      const tab = tabs.find((t) => new URL(t.url).origin === target.origin);
      if (!tab) return worker.clients.openWindow(target.href);
      tab.postMessage({ type: openMessage, url: target.pathname + target.search });
      return tab.focus();
    }),
  );
});

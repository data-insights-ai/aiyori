// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the app worker (worker.ts) caches and what it never touches, and
// what it reads from a push. Pure, so the page's tests check the rules the
// worker runs.

/** How the worker answers a request. `shell`: the cached app (index.html),
 * from the network only while the cache is empty; `cache`: a precached file
 * of the build; `network`: the worker stays out, as if it did not exist, and
 * caches nothing. */
export type Route = 'shell' | 'cache' | 'network';

/** The parts of a Request the rules read. */
export interface RequestFacts {
  url: string;
  method: string;
  mode: RequestMode;
}

/** The page the worker answers every navigation of the app with. */
export const shellPath = '/index.html';

/** The worker's caches are named by this prefix and the build's version. */
const cachePrefix = 'aiyori-shell-';

export function cacheName(version: string): string {
  return cachePrefix + version;
}

/** The caches activate deletes: all but the current version's and the one
 * made before it. A new version takes over the open pages at once
 * (worker.ts), which keep running the previous release's code; its cache
 * serves the files they load later. `caches.keys()` lists the caches in
 * the order they were made; the origin holds no other cache. */
export function staleCaches(names: readonly string[], current: string): string[] {
  return names.filter((name) => name !== current).slice(0, -1);
}

/** The folder of the build's hashed files: one of an older build, which a
 * page of the previous release still loads, is in that release's cache. */
const assets = '/assets/';

/** Paths the worker never answers: the API (with realtime, uploads, files,
 * avatars and everything else personal) and the documentation site, a site
 * of its own. */
const networkOnly = ['/api/', '/docs/'];

export function route(
  request: RequestFacts,
  origin: string,
  precached: ReadonlySet<string>,
): Route {
  if (request.method !== 'GET') return 'network';
  const url = new URL(request.url);
  if (url.origin !== origin) return 'network';
  const path = url.pathname;
  if (path === '/docs' || networkOnly.some((prefix) => path.startsWith(prefix))) return 'network';
  // A page of the app has no file extension; a file the browser opens
  // (llms.txt, an icon) comes from the server.
  if (request.mode === 'navigate') return lastSegment(path).includes('.') ? 'network' : 'shell';
  return url.search === '' && (precached.has(path) || path.startsWith(assets))
    ? 'cache'
    : 'network';
}

function lastSegment(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1);
}

/** Closes this browser's alerts of a conversation (their tag is its id,
 * delivery's pushTag) once a place of it was read here: the main view
 * closes the alerts of no thread, a thread only its own, as each has its
 * own read position. The other devices close theirs by a push
 * (closeRead). */
export async function closeAlerts(
  registration: {
    getNotifications(filter: { tag: string }): Promise<{ data: unknown; close(): void }[]>;
  },
  tag: string,
  thread?: string,
): Promise<void> {
  for (const alert of await registration.getNotifications({ tag })) {
    const data = alert.data as { thread?: unknown } | null;
    if ((typeof data?.thread === 'string' ? data.thread : undefined) === thread) alert.close();
  }
}

/** The ids of alerts read on another device, which a push names. */
export function readAlerts(data: unknown): string[] {
  const read = (data as { read?: unknown } | null)?.read;
  return Array.isArray(read) ? read.filter((id) => typeof id === 'string') : [];
}

/** Whether a push only closes alerts and shows none: it names read ones and
 * has no title. The server sends it only where the browser accepts that
 * (delivery's Withdraw), after this browser said its worker knows it
 * (`withdraws`). */
export function onlyCloses(data: unknown): boolean {
  return readAlerts(data).length > 0 && typeof (data as { title?: unknown }).title !== 'string';
}

/** Closes the alerts read elsewhere. One that replaced such an alert
 * meanwhile has an id of its own, and stays, also about the same message. */
export async function closeRead(
  registration: { getNotifications(): Promise<{ data: unknown; close(): void }[]> },
  read: readonly string[],
): Promise<void> {
  if (read.length === 0) return;
  for (const alert of await registration.getNotifications()) {
    const id = (alert.data as { id?: unknown } | null)?.id;
    if (typeof id === 'string' && read.includes(id)) alert.close();
  }
}

/** Shows on the installed app's icon how many items ask for the person;
 * none takes the number away. Only an installed app has such an icon, and
 * Safari's shows the number once notifications are allowed; a browser that
 * cannot, or may not, leaves the icon as it is. */
export function showOpen(open: number): Promise<void> {
  const app = navigator as Partial<Pick<Navigator, 'setAppBadge' | 'clearAppBadge'>>;
  const shown = open > 0 ? app.setAppBadge?.(open) : app.clearAppBadge?.();
  return (shown ?? Promise.resolve()).catch(() => undefined);
}

/** The number for the icon, which a push brings; none from a server that
 * could not count. */
export function openCount(data: unknown): number | undefined {
  const open = (data as { open?: unknown } | null)?.open;
  return typeof open === 'number' && Number.isInteger(open) && open >= 0 ? open : undefined;
}

/** The page asks the waiting worker to take over (the update notice). */
export const updateMessage = 'aiyori.update';
/** The worker has a tab show the page of an opened alert (useRenewPush). */
export const openMessage = 'aiyori.open';
/** The browser changed the push subscription; the tabs store the new one
 * (useRenewPush). */
export const subscriptionMessage = 'aiyori.subscription';

/** Whether a value is a path of this origin. The URL parser decides, as
 * the browser does: it reads `/\host`, and `/` tab `/host`, as `//host`, another
 * origin. */
export function isLocalPath(value: unknown): value is string {
  if (typeof value !== 'string' || !value.startsWith('/')) return false;
  const base = 'https://aiyori.invalid';
  try {
    return new URL(value, base).origin === base;
  } catch {
    return false;
  }
}

/** A path of this origin, or the start page. */
export function localPath(value: unknown): string {
  return isLocalPath(value) ? value : '/';
}

export interface PushAlert {
  title: string;
  body: string;
  tag: string | undefined;
  url: string;
  /** The thread it tells of; none for the conversation's main view. */
  thread?: string;
  /** Its own, by which a later push closes it (closeRead). */
  id?: string;
}

/** A push the server encrypted for this browser (RFC 8291): a title, a line
 * naming the conversation and why, never message text, the page to open
 * and the thread it is in. Anything else in it is dropped. */
export function pushAlert(data: unknown): PushAlert {
  const value = (typeof data === 'object' && data !== null ? data : {}) as Record<string, unknown>;
  return {
    title: typeof value.title === 'string' ? value.title : 'Aiyori',
    body: typeof value.body === 'string' ? value.body : '',
    tag: typeof value.tag === 'string' ? value.tag : undefined,
    url: localPath(value.url),
    ...(typeof value.thread === 'string' && value.thread !== '' && { thread: value.thread }),
    ...(typeof value.id === 'string' && { id: value.id }),
  };
}

/** The options of a notification: DOM's, with `renotify`, which the
 * TypeScript library leaves out though Chrome and Firefox honour it. */
export interface AlertOptions extends NotificationOptions {
  renotify?: boolean;
}

/** How a notification shows, from the worker's push or from an open tab:
 * a tag keeps one conversation one entry, and with a tag it alerts again
 * (`renotify`), or a later message of that conversation would replace the
 * entry silently, with no banner and no sound (macOS Chrome). */
export function alertOptions(alert: {
  body: string;
  tag: string | undefined;
  url?: string;
  thread?: string;
  id?: string;
  silent?: boolean;
}): AlertOptions {
  return {
    body: alert.body,
    ...(alert.url !== undefined && {
      data: {
        url: alert.url,
        ...(alert.thread !== undefined && { thread: alert.thread }),
        ...(alert.id !== undefined && { id: alert.id }),
      },
    }),
    ...(alert.tag !== undefined && { tag: alert.tag, renotify: true }),
    ...(alert.silent !== undefined && { silent: alert.silent }),
  };
}

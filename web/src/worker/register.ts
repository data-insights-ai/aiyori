// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page's side of the app worker (worker.ts): registering it, noticing a
// new version that the server runs or that took over, loading it when the
// person asks or a part of the page failed, and clearing its caches when
// they sign out.
import { closeAlerts, updateMessage } from './rules';

const script = '/sw.js';

/** The worker runs in a build only, and not in one on the mocks: there
 * MSW's worker holds the scope /, and `pnpm dev` serves no built shell to
 * keep. */
export function appWorkerEnabled(): boolean {
  return (
    import.meta.env.PROD &&
    import.meta.env.MODE !== 'mock' &&
    typeof navigator !== 'undefined' &&
    'serviceWorker' in navigator
  );
}

let registration: Promise<ServiceWorkerRegistration> | undefined;

/** Registers the worker once per page and watches it for a new version. */
export function appRegistration(): Promise<ServiceWorkerRegistration> | undefined {
  if (!appWorkerEnabled()) return undefined;
  registration ??= navigator.serviceWorker
    .register(script, { scope: '/', updateViaCache: 'none' })
    .then((reg) => {
      watchUpdates(reg, navigator.serviceWorker, offer);
      watchTakeover(navigator.serviceWorker, () => {
        location.reload();
      });
      // A tab open for days navigates rarely; coming back to it checks.
      document.addEventListener('visibilitychange', () => {
        if (document.visibilityState === 'visible') void reg.update().catch(() => undefined);
      });
      return reg;
    });
  return registration;
}

/** The page's view of its worker, read at each event: a page that started
 * without one (a first visit) has one once the first install claimed it. */
type Container = Pick<ServiceWorkerContainer, 'addEventListener' | 'controller'>;

/** Calls onWaiting with a new version once it is installed. Since v0.1.35
 * a new worker takes over by itself right after (worker.ts), so this is a
 * moment; a worker of an older build waits until it is asked. An install
 * while no worker controls the page is the first one, which has nothing
 * to replace, so it is no update. */
export function watchUpdates(
  reg: ServiceWorkerRegistration,
  container: Container,
  onWaiting: (worker: ServiceWorker) => void,
): void {
  if (reg.waiting && container.controller) onWaiting(reg.waiting);
  reg.addEventListener('updatefound', () => {
    const next = reg.installing;
    if (!next) return;
    next.addEventListener('statechange', () => {
      if (next.state === 'installed' && container.controller) onWaiting(next);
    });
  });
}

/** A new version: one that is installed and not yet in control, or
 * `reload` when a plain reload loads it: it took over this page, which
 * runs the old code under the new worker, or the page has no worker and
 * the server already runs a newer release. */
export type Update = ServiceWorker | 'reload' | null;

let update: Update = null;
/** This page asked the new version to take over and reloads once it did. */
let requested = false;
/** A part of this page failed (partFailed). */
let failed = false;
/** The server runs a release this page's code cannot work with
 * (requireServerRelease). */
let required = false;
const listeners = new Set<() => void>();

function notify() {
  for (const listener of listeners) listener();
}

/** The offer is a plain reload that only the server's release raised
 * (offerServerRelease without a worker), not a worker's. */
let fromServer = false;

function setUpdate(next: Update, server = false) {
  update = next;
  fromServer = server;
  notify();
}

/** For useSyncExternalStore: the new version, if there is one. */
export const updateStore = {
  subscribe: (listener: () => void): (() => void) => {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },
  get: (): Update => update,
  /** Tests set what the browser would. */
  set: (next: Update) => {
    requested = false;
    failed = false;
    required = false;
    setUpdate(next);
  },
};

/** For useSyncExternalStore: whether the reload is required. */
export const requiredStore = {
  subscribe: updateStore.subscribe,
  get: (): boolean => required,
};

/** A new version is installed. A page with a failed part takes it at once:
 * the failure may be this old code reading the new server. The reload is
 * still the person's (the dialog asks), so no unsaved text goes unasked. */
function offer(worker: ServiceWorker) {
  if (failed) takeOver(worker);
  setUpdate(worker);
}

/** Once per page: when a new worker takes control of a page another worker
 * controlled, the page that asked for it reloads at once; any other tab
 * learns that it runs the old release and offers a plain reload. The first
 * install's claim of an uncontrolled page changes no code and is let be;
 * every change after it is a takeover. */
export function watchTakeover(container: Container, reload: () => void): void {
  let controlled = container.controller !== null;
  container.addEventListener('controllerchange', () => {
    if (!controlled) {
      controlled = true;
      return;
    }
    if (requested) reload();
    else setUpdate('reload');
  });
}

/** The parts of a registration the reload paths read. */
interface Registration {
  update(): Promise<unknown>;
  readonly installing: ServiceWorker | null;
  readonly waiting: ServiceWorker | null;
}

/** The server runs another release than this page (AppVersion). A worker
 * looks for the new build now instead of at the next visit, and
 * watchUpdates offers it once it is installed; while the web image still
 * serves the old build there is nothing to offer. A page without a worker
 * loads the new build by a plain reload. */
export function offerServerRelease(
  reg: Promise<Pick<Registration, 'update'>> | undefined = appRegistration(),
): void {
  if (reg) void reg.then((r) => r.update()).catch(() => undefined);
  else if (!update) setUpdate('reload', true);
}

/** The server runs a release this page's code cannot work with
 * (ServerRelease, incompatible): the required update's dialog asks for
 * the reload instead of the offer, and the worker looks for the new build
 * meanwhile, which reloadLatest takes. */
export function requireServerRelease(
  reg: Promise<Pick<Registration, 'update'>> | undefined = appRegistration(),
): void {
  offerServerRelease(reg);
  if (required) return;
  required = true;
  notify();
}

/** The server runs a release this page works with again (a rollback
 * undone, or the server caught up with this page), or the same one. */
export function settleServerRelease(): void {
  // The server's release no longer asks for a reload, so neither does the
  // offer it raised; a worker's stays.
  if (fromServer) {
    required = false;
    setUpdate(null);
    return;
  }
  if (!required) return;
  required = false;
  notify();
}

/** A part of the page failed (PartBoundary). The first failure takes a
 * new version that is installed, or has the worker look for one now: a
 * page that fails is often an old build reading a newer server. Whether
 * the server runs another release, AppVersion learns; without a worker
 * this offers nothing of its own. */
export function partFailed(
  reg: Promise<Pick<Registration, 'update'>> | undefined = appRegistration(),
) {
  if (failed) return;
  failed = true;
  if (update !== null && update !== 'reload') takeOver(update);
  else if (reg) void reg.then((r) => r.update()).catch(() => undefined);
}

/** Asks an installed version to take over (worker.ts skips waiting). */
function takeOver(worker: ServiceWorker) {
  worker.postMessage({ type: updateMessage });
}

/** Lets the new version take over; watchTakeover reloads this page once it
 * controls it. */
export function applyUpdate(worker: ServiceWorker) {
  requested = true;
  takeOver(worker);
}

/** Loads the new version: lets it take over, or reloads when it already
 * did (it took over by itself, or another tab asked) or the page has no
 * worker. */
export function reloadInto(next: ServiceWorker | 'reload') {
  if (next === 'reload' || next.state === 'activated' || next.state === 'redundant')
    location.reload();
  else applyUpdate(next);
}

/** Resolves once the worker controls the pages or was dropped, asking it
 * to take over should it wait (a worker of a build before v0.1.35). */
function settled(worker: ServiceWorker): Promise<void> {
  return new Promise((resolve) => {
    const check = () => {
      if (worker.state === 'installed') takeOver(worker);
      if (worker.state !== 'activated' && worker.state !== 'redundant') return;
      worker.removeEventListener('statechange', check);
      resolve();
    };
    worker.addEventListener('statechange', check);
    check();
  });
}

/** A reload that reaches the release the server runs, what a failed part's
 * Reload does: into the new version when one is known; otherwise the
 * worker first asks the server for a newer build and lets it take over,
 * so the reload is not answered by the old worker's cache. */
export async function reloadLatest(
  reg: Promise<Registration> | undefined = appRegistration(),
  reload: () => void = () => {
    location.reload();
  },
): Promise<void> {
  if (update !== null) {
    reloadInto(update);
    return;
  }
  const found = await reg?.catch(() => undefined);
  await found?.update().catch(() => undefined);
  const next = found?.installing ?? found?.waiting;
  if (next) {
    requested = true;
    await settled(next);
  }
  reload();
}

const chunkReloadKey = 'aiyori.chunkReload.';

/** The text areas and text fields the person typed in. A field's own
 * start value cannot tell: React writes a controlled field's value into it
 * on every render. A field stays marked while it is on the page, also
 * after its form was sent, since nobody knows yet whether the save
 * worked; typedText counts it only while it holds text, which errs toward
 * asking before a reload. A field that leaves the page leaves the set. */
const typedFields = new WeakSet<EventTarget>();

/** Inputs that hold no text the person typed. */
const notText = new Set(['checkbox', 'radio', 'range', 'color', 'file']);

function markTyped(event: Event) {
  const field = event.target;
  if (field instanceof HTMLTextAreaElement) typedFields.add(field);
  else if (field instanceof HTMLInputElement && !notText.has(field.type)) typedFields.add(field);
}

/** Once per page: marks each text area and text field the person types in
 * (typedText). */
export function watchTyping(root: Pick<Document, 'addEventListener'> = document): void {
  root.addEventListener('input', markTyped, true);
}

/** Whether a field on the page holds text the person typed, which a reload
 * would lose: a composer or an editor (contenteditable) with text, or a
 * text area or field typed in (watchTyping) that still holds some. */
export function typedText(root: ParentNode = document): boolean {
  for (const editable of root.querySelectorAll<HTMLElement>('[contenteditable="true"]'))
    if (editable.textContent.trim() !== '') return true;
  for (const field of root.querySelectorAll<HTMLTextAreaElement | HTMLInputElement>(
    'textarea, input',
  ))
    if (typedFields.has(field) && field.value.trim() !== '') return true;
  return false;
}

/** A build file this page asks for is gone: a release older than the one
 * before the current, whose cache the worker no longer keeps, or a page
 * without a worker. Vite says so with `vite:preloadError` as the page
 * opens a part it had not loaded yet. With no typed text on the page, it
 * loads the current release (reloadLatest), once per missing file, which
 * sessionStorage remembers, so it never loops. With typed text, the update
 * dialog offers the reload instead, so the person can keep the text
 * first. Either way the part that asked shows its boundary's fallback
 * until then. */
export function watchStaleChunks({
  target = window,
  storage = sessionStorageOrNone(),
  reload = () => void reloadLatest(),
  typed = () => typedText(),
}: {
  target?: Pick<EventTarget, 'addEventListener'>;
  storage?: Pick<Storage, 'getItem' | 'setItem'> | undefined;
  reload?: () => void;
  typed?: () => boolean;
} = {}): void {
  target.addEventListener('vite:preloadError', (event) => {
    if (typed()) {
      if (update === null) setUpdate('reload');
      return;
    }
    const payload = (event as Event & { payload?: unknown }).payload;
    const key = chunkReloadKey + (payload instanceof Error ? payload.message : String(payload));
    try {
      if (!storage || storage.getItem(key) !== null) return;
      storage.setItem(key, '1');
    } catch {
      return; // Without a note of it, a reload could loop.
    }
    event.preventDefault();
    reload();
  });
}

function sessionStorageOrNone(): Storage | undefined {
  try {
    return sessionStorage;
  } catch {
    return undefined;
  }
}

/** Deletes the worker's caches. They hold the app's built files only, no
 * one's data, but signing out leaves nothing of the app behind; the next
 * start fills them again. */
export async function clearShellCaches(): Promise<void> {
  if (typeof caches === 'undefined') return;
  const names = await caches.keys();
  await Promise.all(names.map((name) => caches.delete(name)));
}

/** Closes this browser's alerts of a conversation's main view, or of one
 * of its threads, once that was read here. Without the app worker (mock
 * builds, `pnpm dev`) there are none; a failure leaves them to be opened,
 * as before. */
export function closeReadAlerts(conversationId: string, thread?: string): void {
  const registration = appRegistration();
  if (!registration || !conversationId) return;
  void registration.then((reg) => closeAlerts(reg, conversationId, thread)).catch(() => undefined);
}

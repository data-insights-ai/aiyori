// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The page's handle on the crypto engine: in the crypto worker where the
// browser has workers, in the page itself in tests, with a store in
// memory. Either way the engine reaches the server through apiServer.
import {
  type DeviceForgotten,
  type LossAnswer,
  accountSignal,
  onForgetAccount,
  onForgetDevice,
} from '../identity';
import { apiServer } from './apiServer';
import {
  Engine,
  type EngineOps,
  type FromWorker,
  MemoryStore,
  type Server,
  type ToWorker,
  deleteIndexedDbStores,
  fromWire,
  serialized,
  toWire,
} from './crypto';
import {
  clearForgotten,
  forgottenUser,
  isForgotten,
  markForgotten,
  seenSignedIn,
  signedOutOf,
  watchForgotten,
} from './forgottenDevice';

/** An engine and how to let it go: its worker ends, which closes its
 * IndexedDB, and what it was still asked fails with `why`. */
interface Running {
  ops: EngineOps;
  close: (why?: Error) => void;
}

const nobody = 'nobody is signed in';

function inWorker(userId: string, lost: () => void): Running {
  // The name tells the worker whose store to open; Vite finds the worker
  // by its literal URL only.
  const worker = new Worker(new URL('./crypto/worker.ts', import.meta.url), {
    type: 'module',
    name: `aiyori-crypto:${userId}`,
  });
  const send = (m: ToWorker) => {
    worker.postMessage(m);
  };
  const waiting = new Map<number, { resolve: (v: unknown) => void; reject: (e: Error) => void }>();
  let nextId = 0;
  let closed = false;
  worker.onmessage = (event: MessageEvent<FromWorker>) => {
    // What it asked for before it was ended would go out as the next person.
    if (closed) return;
    const m = event.data;
    if (m.kind === 'vanished') {
      lost();
      return;
    }
    if (m.kind === 'result') {
      const w = waiting.get(m.id);
      waiting.delete(m.id);
      if (m.error === undefined) w?.resolve(m.value);
      else w?.reject(fromWire(m.error));
      return;
    }
    const ops = apiServer as unknown as Record<string, (...args: unknown[]) => Promise<unknown>>;
    void (ops[m.method]?.(...m.args) ?? Promise.reject(new Error(m.method))).then(
      (value) => {
        send({ kind: 'answer', id: m.id, value });
      },
      (err: unknown) => {
        send({ kind: 'answer', id: m.id, error: toWire(err) });
      },
    );
  };
  const ops = new Proxy({} as EngineOps, {
    get:
      (_, op: keyof EngineOps) =>
      (...args: unknown[]) =>
        new Promise((resolve, reject) => {
          // An engine held across the end of its session: its worker is gone.
          if (closed) {
            reject(new Error(nobody));
            return;
          }
          const id = nextId++;
          waiting.set(id, { resolve, reject });
          send({ kind: 'call', id, op, args });
        }),
  });
  return {
    ops,
    close: (why = new Error(nobody)) => {
      closed = true;
      worker.terminate();
      for (const w of waiting.values()) w.reject(why);
      waiting.clear();
    },
  };
}

const engines = new Map<string, Running>();
let last: EngineOps | undefined;

// How often the page's engine changed under it, for the page to take
// the next engine and read where the device stands again.
let lostCount = 0;
const lostListeners = new Set<() => void>();

/** Counts the engines whose store vanished while open (the browser evicted
 * it, or the site's data was cleared), and the forgotten devices the
 * person may set up again (signedInAgain): the page then holds a new
 * engine, on an empty store, which finds the device not set up and leads
 * the person to restore it from the key backup. */
export const lostEngines = {
  subscribe: (listener: () => void) => {
    lostListeners.add(listener);
    return () => {
      lostListeners.delete(listener);
    };
  },
  get: () => lostCount,
};

// Another tab forgot this device: the engine closes its databases, so
// their deletion goes through, and the page reads where it stands.
watchForgotten(lose);

/** Drops an engine whose store vanished, or one whose device another tab
 * forgot; the next engineOf starts anew, or refuses. */
function lose(userId: string) {
  if (stop(userId)) changed();
}

/** Stops a person's engine; what is stored of them stays. */
function stop(userId: string, why?: Error): boolean {
  const e = engines.get(userId);
  if (!e) return false;
  e.close(why);
  engines.delete(userId);
  if (last === e.ops) last = undefined;
  return true;
}

function changed() {
  lostCount++;
  for (const listener of lostListeners) listener();
}

/** The server said userId is signed in, in an answer fetched at `at`: a
 * device forgotten before that may be set up again (seenSignedIn), and
 * the page reads where it stands from a new engine. While a sign-out of
 * userId runs, in any tab, the answer only says the session has not ended
 * yet, and the shared mark stays. */
export function signedInAgain(userId: string, at: number) {
  if (seenSignedIn(userId, at)) changed();
}

let persistAsked = false;

/** Asks the browser once per page to keep this origin's storage under
 * pressure (persistent storage), so it does not evict the device's keys.
 * A browser may grant it silently, ask the person or refuse it; refused,
 * an evicted store leads to restoring the device (lostEngines). */
export function keepStore() {
  if (persistAsked || !('storage' in navigator)) return;
  persistAsked = true;
  void navigator.storage
    .persisted()
    .then((kept) => kept || navigator.storage.persist())
    .catch(() => false);
}

// Whose device this tab forgot while its sign-out runs. The shared mark
// (forgottenDevice) says so too, until the sign-out is done; should it be
// cleared meanwhile, this tab still refuses their engine, and deletes
// their databases again once the sign-out is done.
let signingOut: string | undefined;

/** An engine that serves nothing: what a call asks of it fails. */
const refused = new Proxy({} as EngineOps, {
  get: () => () => Promise.reject(new Error('this device was forgotten')),
});

/** The engine of the signed-in person on this browser; one that refuses
 * every call once they forgot this device, until they sign in again, as
 * a new one would create their databases anew (forgottenDevice). */
export function engineOf(userId: string, server: Server = apiServer): EngineOps {
  if (isForgotten(userId) || signingOut === userId) return refused;
  let e = engines.get(userId);
  if (!e) {
    e =
      typeof Worker === 'undefined'
        ? { ops: serialized(new Engine(server, new MemoryStore(), userId)), close: () => undefined }
        : inWorker(userId, () => {
            lose(userId);
          });
    engines.set(userId, e);
    // However the account ends, its keys, commits and messages must not go
    // out with the next session.
    accountSignal().addEventListener('abort', () => {
      stop(userId, new DOMException(nobody, 'AbortError'));
    });
  }
  last = e.ops;
  return e.ops;
}

/** The engine the page asked for last, for what runs outside React (the
 * sealing slot's post and upload, from the composer it gates). */
export function activeEngine(): EngineOps {
  if (!last) throw new Error(nobody);
  return last;
}

/** Ends every engine of the page: its worker, with the person's keys and
 * open store, must not outlive the session, nor serve the next person
 * in this tab, and drops which sign-out it ran for (signingOut). Signing
 * out or in calls it (onForgetAccount), tests too. */
export function forgetEngines() {
  for (const e of engines.values()) e.close();
  engines.clear();
  last = undefined;
  signingOut = undefined;
}

/** Ends the engines as someone signs in or out. Signing in lets a device
 * that was forgotten be set up again; signing out deletes its databases
 * once more, in case something opened them while the sign-out ran. */
async function endSession(signedIn: boolean) {
  const mine = signingOut;
  forgetEngines();
  if (signedIn) {
    clearForgotten();
    return;
  }
  for (const userId of new Set([forgottenUser(), mine]))
    if (userId !== undefined) await deleteIndexedDbStores(userId);
  // Signed out: from now on only a new session takes the mark back.
  if (mine !== undefined) signedOutOf(mine);
}

onForgetAccount((signedIn) => {
  void endSession(signedIn).catch(() => undefined);
});

/** Forgets the person's encryption on this browser as they sign out: the
 * device is revoked on the server while the session still allows it,
 * then its worker ends and both databases go (security.md, On a
 * person's device). When it was not revoked (no current backup, a
 * backup that is full, or the server did not take it), messages may be
 * kept only here: it deletes only once the person confirms the loss; to
 * only sign out it keeps the device set up, as a plain sign-out does,
 * and cancelled the person stays signed in. Forgotten, it answers how to
 * go back should the sign-out fail and the server say the person is still
 * signed in: they may set the device up anew. */
export async function forgetThisDevice(
  userId: string,
  confirmLoss: () => Promise<LossAnswer>,
): Promise<DeviceForgotten> {
  const removal = await engineOf(userId)
    .removeThisDevice()
    .catch(() => 'notRevoked' as const);
  if (removal === 'notRevoked') {
    const answer = await confirmLoss();
    if (answer !== 'forget') return answer === 'cancel' ? 'cancelled' : 'done';
  }
  const since = Date.now();
  markForgotten(userId, since);
  forgetEngines();
  signingOut = userId;
  await deleteIndexedDbStores(userId);
  return (signedIn, at) => {
    // Only the server's word that this person is still signed in, given
    // after the device was forgotten, takes it back; anything else keeps
    // it forgotten, for the sign-out to delete it again.
    if (signedIn !== userId || signingOut !== userId || at < since) return;
    signingOut = undefined;
    if (isForgotten(userId)) clearForgotten();
    changed();
  };
}

onForgetDevice(forgetThisDevice);

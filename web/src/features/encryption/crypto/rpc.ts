// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The messages between the page and the crypto worker: the page calls the
// engine; the engine calls the server, which the page answers through the
// API (with its session and, in mock mode, its mocks).
import type { Engine } from './engine';
import { BackupFull, ClockOff, Conflict, Refused, type Server } from './server';

/** The engine's operations as the page calls them. */
export type EngineOps = {
  [K in keyof Engine]: Engine[K] extends (...args: infer A) => Promise<infer R>
    ? (...args: A) => Promise<R>
    : never;
};

/** An error as it crosses to the other side: its kind (the Error's
 * name) survives, so either side tells a Conflict, a refusal or a device
 * not ready yet from any other failure. */
export interface WireError {
  message: string;
  name: string;
  status?: number;
  type?: string | undefined;
}

export type ToWorker =
  | { kind: 'call'; id: number; op: keyof EngineOps; args: unknown[] }
  | { kind: 'answer'; id: number; value?: unknown; error?: WireError };

export type FromWorker =
  | { kind: 'result'; id: number; value?: unknown; error?: WireError }
  | { kind: 'server'; id: number; method: keyof Server; args: unknown[] }
  /** The store is gone while open (indexedDbStore): the worker is done. */
  | { kind: 'vanished' };

export function toWire(err: unknown): WireError {
  if (!(err instanceof Error)) return { message: String(err), name: 'Error' };
  return {
    message: err.message,
    name: err.name,
    ...(err instanceof Refused ? { status: err.status, type: err.type } : {}),
  };
}

/** The error again, as the class the engine tells apart where it has one.
 * Its message may hold what the engine worked on, so a failure report
 * names only its kind and a fixed code (reportCode, src/app/failures). */
export function fromWire(w: WireError): Error {
  return Object.assign(errorOf(w), { reportCode: 'crypto-engine' });
}

function errorOf(w: WireError): Error {
  if (w.name === 'Conflict') return new Conflict(w.message);
  if (w.name === 'BackupFull') return new BackupFull();
  if (w.name === 'ClockOff') return new ClockOff();
  if (w.name === 'Refused') return new Refused(w.status ?? 400, w.message, w.type);
  const e = new Error(w.message);
  e.name = w.name;
  return e;
}

/** The engine taking one operation at a time, in the order asked. An
 * operation brings a channel's group up to date and saves its state, and
 * every one may pin people's keys and write to the backup, which all
 * channels share: two at once would commit the same group twice, or save
 * an older state over a newer one and use a ratchet's key again. Calls
 * inside the engine are not queued, so none waits for itself. With a
 * lock's name, each operation also holds that Web Lock, which the
 * person's other tabs take for theirs: they share the device's store. */
export function serialized(engine: Engine, lock?: string): EngineOps {
  let tail: Promise<unknown> = Promise.resolve();
  // Looked up on each call: a browser without Web Locks, and tests, have
  // none.
  const held = (op: () => unknown): Promise<unknown> => {
    const { navigator } = globalThis as { navigator?: { locks?: LockManager } };
    const locks = navigator?.locks;
    if (lock === undefined || !locks) return Promise.resolve().then(op);
    return locks.request(lock, () => op());
  };
  return new Proxy(engine, {
    get(target, op) {
      const value: unknown = Reflect.get(target, op, target);
      if (typeof value !== 'function') return value;
      return (...args: unknown[]) => {
        const run = tail.then(() =>
          held(() => (value as (...a: unknown[]) => unknown).apply(target, args)),
        );
        tail = run.catch(() => undefined);
        return run;
      };
    },
  });
}

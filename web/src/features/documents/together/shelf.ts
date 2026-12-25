// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { documentSchema } from '../schema';
import { type Kept, readable } from './state';

/** Where a document's unsent edits outlast a reload. */
export interface Shelf {
  get: () => Kept | undefined;
  put: (kept: Kept) => void;
  clear: () => void;
  /** Whether what was put is there after a reload. */
  lasting: () => boolean;
  /** Keeps the shelf for work that outlasts the page (edits still on their
   * way), before anyone else takes it. */
  until: (work: Promise<unknown>) => void;
}

/** Where shelves are kept, by their key. Both are asked under the key's
 * lock, or only to try the filled ones first. */
export interface Slots {
  filled: (key: string) => boolean | Promise<boolean>;
  /** The shelf of a key; its writes go to `works` where they take time. */
  shelf: (key: string, works: Promise<unknown>[]) => Shelf | Promise<Shelf>;
}

/** Keeps nothing, and leaves what is kept alone. */
const nowhere: Shelf = {
  get: () => undefined,
  put: () => undefined,
  clear: () => undefined,
  lasting: () => false,
  until: () => undefined,
};

/** How many tabs of one person keep edits of the same document apart. */
const tabs = 5;

/** This device's shelf for a person's edits of a document. It holds the
 * document they were made on too, only while there are any
 * (docs/explanation/security.md, On a person's device); as its key starts
 * with `aiyori.`, it goes when the person signs out. */
function onDevice(key: string, works: Promise<unknown>[]): Shelf {
  let lasting = true;
  return {
    get: () => {
      try {
        return JSON.parse(read(key) ?? '') as Kept;
      } catch {
        return undefined;
      }
    },
    put: (kept) => {
      try {
        localStorage.setItem(key, JSON.stringify(kept));
        lasting = true;
      } catch {
        // No room, or storage is blocked: the edits are still on screen,
        // and closing the page asks first (DocumentEditor).
        lasting = false;
      }
    },
    clear: () => {
      try {
        localStorage.removeItem(key);
      } catch {
        // Storage is blocked, so nothing is kept.
      }
    },
    lasting: () => lasting,
    until: (work) => {
      works.push(work);
    },
  };
}

const thisDevice: Slots = { filled: (key) => read(key) !== null, shelf: onDevice };

function read(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

/** The documents this tab is leaving, until their edits under way are
 * through and the browser freed the lock: the page may be shown again at
 * once, laid out for another width, and would send the same edits. */
const leaving = new Map<string, Promise<unknown>>();

/** The last page of each document to ask for a shelf: the next one waits
 * for it, so one that is gone before it had its shelf gives it back
 * first. */
const asking = new Map<string, Promise<unknown>>();

/** The key of a person's first shelf of a document; further ones add a
 * number. */
const firstKey = (person: string, documentId: string) => `aiyori.document.${person}.${documentId}`;

/**
 * Takes a shelf of a document for as long as `until` lasts and the work it
 * was given: one tab has it, by a lock the browser frees when the tab
 * goes. A second tab has one of its own, whose edits would mix with the
 * first one's. A shelf that a closed tab left something on comes first;
 * one that only another release can read stays as it is.
 */
export async function takeShelf(
  person: string,
  documentId: string,
  until: AbortSignal,
  slots = thisDevice,
): Promise<Shelf> {
  return (await inTurn(firstKey(person, documentId), until, slots, false)) ?? nowhere;
}

/** Takes a further shelf that a closed tab left something on, if any. */
export const takeLeft = (
  person: string,
  documentId: string,
  until: AbortSignal,
  slots = thisDevice,
) => inTurn(firstKey(person, documentId), until, slots, true);

/** Removes what this device keeps of a document for a person, whichever
 * tab wrote it. */
export function forgetDocument(person: string, documentId: string) {
  const first = firstKey(person, documentId);
  for (const key of keysOf(first)) onDevice(key, []).clear();
}

const keysOf = (first: string) =>
  Array.from({ length: tabs }, (_, i) => (i === 0 ? first : `${first}.${String(i)}`));

function inTurn(first: string, until: AbortSignal, slots: Slots, onlyLeft: boolean) {
  const taken = (asking.get(first) ?? Promise.resolve()).then(() =>
    take(first, until, slots, onlyLeft),
  );
  asking.set(first, taken);
  return taken.finally(() => {
    if (asking.get(first) === taken) asking.delete(first);
  });
}

async function take(
  first: string,
  until: AbortSignal,
  slots: Slots,
  onlyLeft: boolean,
): Promise<Shelf | undefined> {
  // Absent where the page is not served over TLS and in unit tests: one
  // shelf then, which the page has.
  const locks = (navigator as { locks?: LockManager }).locks;
  if (onlyLeft && !locks) return undefined;
  // What the page itself is leaving is not left behind.
  if (!onlyLeft) await leaving.get(first);
  const works: Promise<unknown>[] = [];
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  let held: Promise<unknown> = Promise.resolve();
  const leave = () => {
    // The editor's own cleanup, in the same turn, may still add its work.
    const gone = Promise.all([
      leaving.get(first),
      Promise.resolve()
        .then(() => Promise.allSettled(works))
        .then(() => {
          release();
          return held;
        }),
    ]).finally(() => {
      if (leaving.get(first) === gone) leaving.delete(first);
    });
    leaving.set(first, gone);
  };
  const keys = await inOrder(slots, locks ? keysOf(first) : [first], onlyLeft);
  for (const key of keys) {
    const lock = locks && request(locks, key, released);
    if (lock && !(await lock.taken)) continue;
    held = Promise.all([held, lock?.held]);
    const shelf = await slots.shelf(key, works);
    const kept = shelf.get();
    // Read under the lock: its last holder may just have cleared it.
    if (onlyLeft ? !readableShelf(kept) : (await slots.filled(key)) && !readableShelf(kept))
      continue;
    if (until.aborted) leave();
    else until.addEventListener('abort', leave, { once: true });
    return shelf;
  }
  release();
  return undefined;
}

/** The filled shelves first; those alone where only they are asked for. */
async function inOrder(slots: Slots, keys: string[], onlyFilled: boolean) {
  const filled = await Promise.all(keys.map(async (k) => slots.filled(k)));
  const free = onlyFilled ? [] : keys.filter((_, i) => !filled[i]);
  return [...keys.filter((_, i) => filled[i]), ...free];
}

const readableShelf = (kept: Kept | undefined) =>
  kept !== undefined && readable(documentSchema, kept);

/** Asks for a lock, held until `released` when it is free. */
function request(locks: LockManager, key: string, released: Promise<void>) {
  let held: Promise<unknown> = Promise.resolve();
  const taken = new Promise<boolean>((resolve) => {
    held = locks.request(key, { ifAvailable: true }, (lock) => {
      resolve(lock !== null);
      return lock ? released : undefined;
    });
  });
  return { taken, held };
}

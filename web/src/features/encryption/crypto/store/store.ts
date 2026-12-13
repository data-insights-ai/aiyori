// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Where a device keeps its keys, its groups' states and what it decrypted:
// in the browser IndexedDB, sealed with a key the browser keeps and never
// hands out (indexedDb.ts); in tests a map.

/** A device's local store of bytes by key. */
export interface Store {
  get(key: string): Promise<Uint8Array | undefined>;
  put(key: string, value: Uint8Array): Promise<void>;
  delete(key: string): Promise<void>;
  /** The keys that start with prefix. */
  keys(prefix: string): Promise<string[]>;
}

/** A store in memory. */
export class MemoryStore implements Store {
  private readonly data = new Map<string, Uint8Array>();

  get(key: string) {
    return Promise.resolve(this.data.get(key));
  }

  put(key: string, value: Uint8Array) {
    this.data.set(key, value);
    return Promise.resolve();
  }

  delete(key: string) {
    this.data.delete(key);
    return Promise.resolve();
  }

  keys(prefix: string) {
    return Promise.resolve([...this.data.keys()].filter((k) => k.startsWith(prefix)));
  }
}

const encoder = new TextEncoder();
const decoder = new TextDecoder();

export async function getJson<T>(store: Store, key: string): Promise<T | undefined> {
  const b = await store.get(key);
  return b === undefined ? undefined : (JSON.parse(decoder.decode(b)) as T);
}

export const putJson = (store: Store, key: string, value: unknown) =>
  store.put(key, encoder.encode(JSON.stringify(value)));

// Whether a channel is end-to-end encrypted is one-way on this browser
// (docs/explanation/encryption.md, "In the browser"): once the server called it encrypted,
// or a device keeps a group of it, the server saying otherwise later makes
// nobody write plain text into it.

/** The channels known encrypted on this browser: marked when the server
 * called one so, and whenever a device stores a group of one. Kept apart
 * from the store, which the crypto worker holds, so the page asks it at
 * once; a reset of the keys keeps it. */
export interface Marks {
  has(channelId: string): Promise<boolean>;
  /** Marks the channel and tells the person's tabs. */
  add(channelId: string): Promise<void>;
  all(): Promise<string[]>;
  /** Lets go of what the marks hold open. */
  close(): void;
}

/** Marks in memory, where the browser has no IndexedDB (tests). */
export class MemoryMarks implements Marks {
  private readonly channels = new Set<string>();

  has(channelId: string) {
    return Promise.resolve(this.channels.has(channelId));
  }

  add(channelId: string) {
    this.channels.add(channelId);
    return Promise.resolve();
  }

  all() {
    return Promise.resolve([...this.channels]);
  }

  close() {
    // Nothing held open.
  }
}

/** What a device keeps of a channel's group: its current state, an
 * earlier generation's, and the join it waits for; each key goes on with
 * the channel's id. */
const keptPrefixes = ['group:', 'archive:', 'joined:', 'pending:'];

/** The channel a key of the store keeps a group of, if any. */
export function channelOfKept(key: string): string | undefined {
  const prefix = keptPrefixes.find((p) => key.startsWith(p));
  return prefix === undefined ? undefined : key.slice(prefix.length, prefix.length + 36);
}

/** The store, marking each channel it keeps a group of as it is written
 * or deleted: the worker's joins reach the marks, and the person's tabs, at
 * once, and a reset of the keys (Engine.enroll) leaves no channel it held
 * unmarked. */
export function withMarks(store: Store, marks: Marks): Store {
  return {
    ...store,
    get: (k) => store.get(k),
    async delete(k) {
      const channel = channelOfKept(k);
      if (channel !== undefined) await marks.add(channel);
      await store.delete(k);
    },
    keys: (prefix) => store.keys(prefix),
    async put(k, value) {
      await store.put(k, value);
      const channel = channelOfKept(k);
      if (channel !== undefined) await marks.add(channel);
    },
  };
}

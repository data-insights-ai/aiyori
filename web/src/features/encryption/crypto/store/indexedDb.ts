// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The device's store in IndexedDB, one database per person. Every value is
// sealed with AES-GCM under a key the browser made non-extractable and keeps
// in the same database: script can use it but never read it out. So script
// that runs in this origin (an injected one too) can open the values only
// while it runs here, and cannot take the key away to open a copy of them
// later. It does not guard against whoever copies the browser profile,
// which holds the key with the database (docs/explanation/encryption.md,
// "In the browser").
import { type Marks, type Store, withMarks } from './store';

const request = <T>(r: IDBRequest<T>) =>
  new Promise<T>((resolve, reject) => {
    r.onsuccess = () => {
      resolve(r.result);
    };
    r.onerror = () => {
      reject(r.error ?? new Error('IndexedDB'));
    };
  });

/** Opens a database with its object stores. It closes when another
 * connection asks to change or delete it (a newer release's upgrade, or
 * the site's data being cleared), instead of blocking that for as long as
 * a tab stays open; a deletion, and a close the browser forced (the store
 * evicted), call `vanished`. */
async function openDb(name: string, stores: string[], vanished?: () => void) {
  const r = indexedDB.open(name, 1);
  r.onupgradeneeded = () => {
    for (const store of stores) r.result.createObjectStore(store);
  };
  const db = await request(r);
  db.onversionchange = (event) => {
    db.close();
    if (event.newVersion === null) vanished?.();
  };
  db.onclose = () => vanished?.();
  return db;
}

/** The store's sealing key. Two tabs may open a new store at once, so the
 * key is made first and then kept only if none is there yet, in one
 * transaction: whoever comes second takes the key kept, never seals
 * under one of its own that the other's put would replace. */
async function sealingKey(db: IDBDatabase): Promise<CryptoKey> {
  const kept: unknown = await request(db.transaction('meta').objectStore('meta').get('key'));
  if (kept instanceof CryptoKey) return kept;
  const made = await crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, [
    'encrypt',
    'decrypt',
  ]);
  const meta = db.transaction('meta', 'readwrite').objectStore('meta');
  return new Promise<CryptoKey>((resolve, reject) => {
    const read = meta.get('key');
    read.onerror = () => {
      reject(read.error ?? new Error('IndexedDB'));
    };
    read.onsuccess = () => {
      const first: unknown = read.result;
      if (first instanceof CryptoKey) {
        resolve(first);
        return;
      }
      request(meta.add(made, 'key')).then(() => {
        resolve(made);
      }, reject);
    };
  });
}

/** The person's store on this browser; `vanished` is called when it is
 * gone while open, and the device must be restored. */
export async function indexedDbStore(userId: string, vanished?: () => void): Promise<Store> {
  const db = await openDb(`aiyori-e2ee-${userId}`, ['kv', 'meta'], vanished);
  const key = await sealingKey(db);
  const kv = (mode: IDBTransactionMode = 'readonly') =>
    db.transaction('kv', mode).objectStore('kv');
  return withMarks(
    {
      async get(k) {
        const sealed = (await request(kv().get(k))) as Uint8Array | undefined;
        if (!sealed) return undefined;
        const iv = sealed.slice(0, 12);
        const additionalData = new TextEncoder().encode(k);
        return new Uint8Array(
          await crypto.subtle.decrypt(
            { name: 'AES-GCM', iv, additionalData },
            key,
            sealed.slice(12),
          ),
        );
      },
      async put(k, value) {
        const iv = crypto.getRandomValues(new Uint8Array(12));
        const additionalData = new TextEncoder().encode(k);
        const ct = new Uint8Array(
          await crypto.subtle.encrypt(
            { name: 'AES-GCM', iv, additionalData },
            key,
            new Uint8Array(value),
          ),
        );
        const sealed = new Uint8Array(12 + ct.length);
        sealed.set(iv);
        sealed.set(ct, 12);
        await request(kv('readwrite').put(sealed, k));
      },
      async delete(k) {
        await request(kv('readwrite').delete(k));
      },
      async keys(prefix) {
        const range = prefix === '' ? undefined : IDBKeyRange.bound(prefix, `${prefix}￿`);
        return (await request(kv().getAllKeys(range))).map(String);
      },
    },
    await indexedDbMarks(userId),
  );
}

/** The channel on which a person's tabs and crypto workers tell each other
 * of each channel marked encrypted. */
export const sealedTopic = (userId: string) => `aiyori-sealed-${userId}`;

/** The person's marks of encrypted channels: a small database of its own,
 * which the crypto worker never holds for long, so the page reads it at
 * once. Its values are only channel ids, which the server knows. */
export async function indexedDbMarks(userId: string): Promise<Marks> {
  const db = await openDb(`aiyori-sealed-${userId}`, ['marks']);
  const marks = (mode: IDBTransactionMode = 'readonly') =>
    db.transaction('marks', mode).objectStore('marks');
  const tabs =
    typeof BroadcastChannel === 'undefined' ? undefined : new BroadcastChannel(sealedTopic(userId));
  return {
    async has(channelId) {
      return (await request(marks().getKey(channelId))) !== undefined;
    },
    async add(channelId) {
      if ((await request(marks().getKey(channelId))) !== undefined) return;
      await request(marks('readwrite').put(1, channelId));
      tabs?.postMessage(channelId);
    },
    async all() {
      return (await request(marks().getAllKeys())).map(String);
    },
    close() {
      tabs?.close();
      db.close();
    },
  };
}

/** Deletes the person's store and marks on this browser (signing out and
 * forgetting the device). Another tab's open connection closes on the
 * deletion (openDb), so it is not held up. */
export async function deleteIndexedDbStores(userId: string): Promise<void> {
  if (typeof indexedDB === 'undefined') return;
  for (const name of [`aiyori-e2ee-${userId}`, `aiyori-sealed-${userId}`])
    await request(indexedDB.deleteDatabase(name));
}

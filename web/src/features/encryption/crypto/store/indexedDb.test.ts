// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Two tabs that open a new device store at once must seal under one key:
// a value one seals the other opens. The double below keeps what the race
// turns on: requests answer asynchronously, a transaction runs its
// requests in order, and a readwrite transaction waits for the readwrite
// transactions on its stores begun before it.
import { indexedDbStore } from './indexedDb';

interface Request {
  result?: unknown;
  error?: unknown;
  onsuccess?: () => void;
  onerror?: () => void;
  onupgradeneeded?: () => void;
}

class Transaction {
  private pending = 0;
  private chain: Promise<void>;
  private finish: () => void = () => undefined;

  constructor(
    private readonly db: Database,
    names: string[],
    readwrite: boolean,
  ) {
    const before = readwrite ? names.map((n) => db.locks.get(n) ?? Promise.resolve()) : [];
    this.chain = Promise.all(before).then(() => undefined);
    if (readwrite) {
      const done = new Promise<void>((resolve) => {
        this.finish = resolve;
      });
      for (const n of names) db.locks.set(n, done);
    }
  }

  objectStore(name: string) {
    const rows = this.db.stores.get(name);
    if (!rows) throw new Error(`no store ${name}`);
    const run = (op: () => unknown) => this.request(op);
    return {
      get: (k: string) => run(() => rows.get(k)),
      getKey: (k: string) => run(() => (rows.has(k) ? k : undefined)),
      getAllKeys: () => run(() => [...rows.keys()].sort()),
      put: (v: unknown, k: string) =>
        run(() => {
          rows.set(k, v);
          return k;
        }),
      delete: (k: string) =>
        run(() => {
          rows.delete(k);
        }),
      add: (v: unknown, k: string) =>
        run(() => {
          if (rows.has(k)) throw new Error('ConstraintError');
          rows.set(k, v);
          return k;
        }),
    };
  }

  private request(op: () => unknown): Request {
    const r: Request = {};
    this.pending++;
    this.chain = this.chain.then(() => {
      try {
        r.result = op();
        r.onsuccess?.();
      } catch (e) {
        r.error = e;
        r.onerror?.();
      }
      // A transaction commits once a callback leaves nothing to do.
      if (--this.pending === 0) this.finish();
    });
    return r;
  }
}

class Database {
  readonly stores = new Map<string, Map<string, unknown>>();
  readonly locks = new Map<string, Promise<void>>();
  onversionchange: unknown;
  onclose: unknown;
  createObjectStore(name: string) {
    this.stores.set(name, new Map());
  }
  transaction(names: string | string[], mode = 'readonly') {
    return new Transaction(this, [names].flat(), mode === 'readwrite');
  }
  close() {
    // Nothing held open.
  }
}

function memoryIndexedDb() {
  const databases = new Map<string, Database>();
  return {
    open(name: string) {
      const r: Request = {};
      void Promise.resolve().then(() => {
        let db = databases.get(name);
        r.result = db;
        if (!db) {
          db = new Database();
          databases.set(name, db);
          r.result = db;
          r.onupgradeneeded?.();
        }
        r.onsuccess?.();
      });
      return r;
    },
  };
}

test('two tabs opening a new store at once seal under one key', async () => {
  vi.stubGlobal('indexedDB', memoryIndexedDb());
  vi.stubGlobal('BroadcastChannel', undefined);
  const [first, second] = await Promise.all([indexedDbStore('ada'), indexedDbStore('ada')]);
  await first.put('device', Uint8Array.of(7));
  expect(await second.get('device')).toEqual(Uint8Array.of(7));
  vi.unstubAllGlobals();
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The crypto worker (docs/adr/0006): keys and group states live here and
// in its sealed IndexedDB, never on the page. The first message names the
// person whose store it opens.
import { Engine } from './engine';
import { indexedDbStore } from './store';
import { type FromWorker, type ToWorker, fromWire, serialized, toWire } from './rpc';
import type { Server } from './server';

const post = (m: FromWorker) => {
  postMessage(m);
};

const waiting = new Map<number, { resolve: (v: unknown) => void; reject: (e: Error) => void }>();
let nextId = 0;

const server = new Proxy({} as Server, {
  get:
    (_, method: keyof Server) =>
    (...args: unknown[]) =>
      new Promise((resolve, reject) => {
        const id = nextId++;
        waiting.set(id, { resolve, reject });
        post({ kind: 'server', id, method, args });
      }),
});

const userId = self.name.replace(/^aiyori-crypto:/, '');
const engine = indexedDbStore(userId, () => {
  post({ kind: 'vanished' });
}).then((store) =>
  // Every tab of the person runs its own worker on the same store.
  serialized(new Engine(server, store, userId), self.name),
);

async function call(m: Extract<ToWorker, { kind: 'call' }>) {
  try {
    const e = await engine;
    const ops = e as unknown as Record<string, (...args: unknown[]) => Promise<unknown>>;
    post({ kind: 'result', id: m.id, value: await ops[m.op]?.(...m.args) });
  } catch (err) {
    post({ kind: 'result', id: m.id, error: toWire(err) });
  }
}

self.onmessage = (event: MessageEvent<ToWorker>) => {
  const m = event.data;
  if (m.kind === 'call') {
    void call(m);
    return;
  }
  const w = waiting.get(m.id);
  waiting.delete(m.id);
  if (m.error === undefined) w?.resolve(m.value);
  else w?.reject(fromWire(m.error));
};

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The key backup of the mock server (testing.ts), as the server keeps it:
// a renewal of the backup key started in a browser session alone writes
// the next generation and switches to it; each generation has its own cap.
import { toBase64 } from '../bytes';
import { BackupFull, Conflict, type Server, type ServerEntry, type ServerKeys } from '../server';

/** The part of the mock server's state a backup touches. */
export interface Backups {
  readonly entries: Map<string, (ServerEntry & { dedupe: string })[]>;
  readonly renewals: Map<string, string>;
  maxEntries: number;
}

export function startRenewal(w: Backups, me: string, k: ServerKeys) {
  const renewal = crypto.randomUUID();
  w.renewals.set(me, renewal);
  const list = w.entries.get(me) ?? [];
  w.entries.set(
    me,
    list.filter((e) => e.generation !== k.generation + 1),
  );
  return Promise.resolve({ renewal, generation: k.generation + 1 });
}

export function rotate(w: Backups, me: string, k: ServerKeys, r: Parameters<Server['rotate']>[0]) {
  if (r.generation !== k.generation + 1 || r.renewal !== w.renewals.get(me))
    return Promise.reject(new Conflict('generation'));
  w.renewals.delete(me);
  k.recovery = r.recovery;
  k.passkeys = [r.passkey];
  k.generation = r.generation;
  return Promise.resolve();
}

export function addEntry(
  w: Backups,
  me: string,
  k: ServerKeys,
  e: Parameters<Server['addEntry']>[0],
) {
  const pending = e.generation === k.generation + 1 && e.renewal === w.renewals.get(me);
  if (e.generation !== k.generation && !pending) return Promise.reject(new Conflict('generation'));
  const list = w.entries.get(me) ?? [];
  const dedupe = toBase64(e.dedupe);
  if (list.some((x) => x.generation === e.generation && x.dedupe === dedupe))
    return Promise.resolve();
  if (list.filter((x) => x.generation === e.generation).length >= w.maxEntries)
    return Promise.reject(new BackupFull());
  list.push({ generation: e.generation, data: e.data, dedupe });
  w.entries.set(me, list);
  return Promise.resolve();
}

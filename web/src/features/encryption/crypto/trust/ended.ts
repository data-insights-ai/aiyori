// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Since when this device knows that something ended in a channel's group: a
// key was revoked, or a person left. A commit from that epoch on came
// after it; an earlier one may have come before, whenever this device
// reads it, so it is no breach. The group's epoch is the server's word: one
// that claims it too high only hides a flag, and a later roster's lower
// epoch corrects it.
import { type Store, getJson, putJson } from '../store';

/** By what ended ("user:key" or a user), the epoch it was first known at. */
export type Ended = Record<string, number>;

export const ended = async (store: Store, name: string): Promise<Ended> =>
  (await getJson<Ended>(store, name)) ?? {};

/** Keeps the people as gone by the epoch, the last time each left, and
 * nobody as gone later than it: asked at every roster, so that one false
 * epoch does not stay. */
export async function noteLeft(
  store: Store,
  name: string,
  people: readonly string[],
  epoch: number,
) {
  const known = Object.entries(await ended(store, name));
  if (people.length === 0 && known.every(([, at]) => at <= epoch)) return;
  const kept = known.map(([u, at]) => [u, Math.min(at, epoch)] as const);
  await putJson(store, name, Object.fromEntries([...kept, ...people.map((u) => [u, epoch])]));
}

/** Keeps the keys as revoked by the epoch, the earliest one told of each:
 * a revocation is never undone. */
export async function noteRevoked(
  store: Store,
  name: string,
  keys: Iterable<string>,
  epoch: number,
): Promise<Ended> {
  const known = new Map(Object.entries(await ended(store, name)));
  const later = [...keys].filter((k) => epoch < (known.get(k) ?? Infinity));
  if (later.length === 0) return Object.fromEntries(known);
  for (const k of later) known.set(k, epoch);
  const all = Object.fromEntries(known);
  await putJson(store, name, all);
  return all;
}

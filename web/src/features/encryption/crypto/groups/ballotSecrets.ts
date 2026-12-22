// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The epochs' ballot secrets a device keeps (docs/explanation/documents-and-polls.md, "Polls, sealed"):
// each epoch's MLS exporter value for sealed ballots, written as the
// device records the epoch and overwritten when it differs, erased a
// grace window after the device reached a later epoch, and all of a
// channel's erased once the device leaves its group. A ballot the device
// opened stays opened (ballots/); one it lists only after its epoch's
// secret went counts as one it cannot open.
import type { ClientState } from 'ts-mls';

import { toBase64 } from '../bytes';
import * as mls from '../mls';
import { Refused } from '../server';
import { type Store, getJson, putJson } from '../store';

/** How long a superseded epoch's ballot secret stays: a device that was
 * away still opens the ballots of the epochs it caught up on, a stolen
 * device no older ones. */
export const ballotGraceMs = 7 * 24 * 60 * 60_000;

interface Kept {
  secret: string;
  /** When this device first reached a later epoch of the group. */
  supersededAt?: number;
}

/** Where a group's epoch is: its generation and its epoch in it. */
export interface Place {
  g: number;
  e: number;
}

const keyOf = (channelId: string, at: Place) =>
  `ballotKey:${mls.groupIdOf(channelId, at.g)}:${String(at.e)}`;

/** The generation and epoch of a channel's ballot secret's key:
 * ballotKey:{channelId}:{e} for the first generation, ballotKey:
 * {channelId}#{g}:{e} for later ones (mls.groupIdOf). */
function placeOf(channelId: string, key: string): Place | undefined {
  const m = /^(?:#(\d+))?:(\d+)$/.exec(key.slice(`ballotKey:${channelId}`.length));
  return m ? { g: Number(m[1] ?? 0), e: Number(m[2]) } : undefined;
}

/** Keeps the state's epoch's ballot secret, and marks or erases the
 * channel's earlier ones. A state of an earlier generation than one the
 * device keeps a secret of (an archived generation walked forward to read
 * its messages) gets none: a stolen store would otherwise open that
 * generation's ballots anew, each with a fresh grace window. */
export async function keepBallotSecret(store: Store, channelId: string, state: ClientState) {
  const at = { g: mls.groupGeneration(state), e: Number(mls.epoch(state)) };
  const later = (await store.keys(`ballotKey:${channelId}`)).some(
    (k) => (placeOf(channelId, k)?.g ?? -1) > at.g,
  );
  if (later) return;
  const key = keyOf(channelId, at);
  const secret = toBase64(await mls.ballotSecret(state));
  const kept = await getJson<Kept>(store, key);
  if (kept?.secret !== secret) await putJson(store, key, { secret } satisfies Kept);
  await sweepBallotSecrets(store, channelId, at);
}

/** Marks every epoch of the channel's groups before `current` superseded
 * now (earlier generations whole, and the current one's earlier epochs),
 * and erases those superseded longer than the grace window. */
export async function sweepBallotSecrets(store: Store, channelId: string, current: Place) {
  const now = Date.now();
  for (const key of await store.keys(`ballotKey:${channelId}`)) {
    const at = placeOf(channelId, key);
    if (!at || at.g > current.g || (at.g === current.g && at.e >= current.e)) continue;
    const kept = await getJson<Kept>(store, key);
    if (!kept) continue;
    if (kept.supersededAt === undefined) await putJson(store, key, { ...kept, supersededAt: now });
    else if (now - kept.supersededAt > ballotGraceMs) await store.delete(key);
  }
}

/** Erases every channel's ballot secrets superseded longer than the grace
 * window, as the engine starts: a channel nobody opens keeps none past
 * it. Marking happens as the device reaches a later epoch. */
export async function sweepEveryBallotSecret(store: Store) {
  const now = Date.now();
  for (const key of await store.keys('ballotKey:')) {
    const kept = await getJson<Kept>(store, key);
    if (kept?.supersededAt !== undefined && now - kept.supersededAt > ballotGraceMs)
      await store.delete(key);
  }
}

/** The ballot secret of an epoch of the channel's groups, while the
 * device keeps it. */
export async function ballotSecretAt(store: Store, channelId: string, at: Place) {
  return (await getJson<Kept>(store, keyOf(channelId, at)))?.secret;
}

/** What get answers of the server for a channel; refused as no member of
 * it any more (404), the device first erases the channel's ballot
 * secrets: no ballot of it is opened from here on. */
export async function erasingOnLeave<T>(
  store: Store,
  channelId: string,
  get: () => Promise<T>,
): Promise<T> {
  try {
    return await get();
  } catch (e) {
    if (e instanceof Refused && e.status === 404) await eraseBallotSecrets(store, channelId);
    throw e;
  }
}

/** Erases every ballot secret of a channel's groups: the device left. */
export async function eraseBallotSecrets(store: Store, channelId: string) {
  for (const key of await store.keys(`ballotKey:${channelId}`)) await store.delete(key);
}

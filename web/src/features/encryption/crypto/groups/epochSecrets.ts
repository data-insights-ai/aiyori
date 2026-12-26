// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The epochs' exporter secrets a device keeps (docs/explanation/documents-and-polls.md, "Polls, sealed"
// and "Documents, sealed"): each epoch's MLS exporter values for sealed
// ballots and for sealed documents, written as the device records the
// epoch and overwritten when they differ, erased a grace window after the
// device reached a later epoch, and all of a channel's erased once the
// device leaves its group. A ballot the device opened stays opened
// (ballots/), and so does a document's text; one it lists only after its
// epoch's secret went counts as one it cannot open.
import type { ClientState } from 'ts-mls';

import { problemType } from '../../../../api/problem';
import { toBase64 } from '../bytes';
import * as mls from '../mls';
import { Refused } from '../server';
import { type Store, getJson, putJson } from '../store';

/** How long a superseded epoch's secrets stay: a device that was away
 * still opens the ballots and documents of the epochs it caught up on, a
 * stolen device no older ones. */
export const secretGraceMs = 7 * 24 * 60 * 60_000;

const uses: readonly mls.SecretUse[] = ['ballot', 'document'];

interface Kept {
  secret: string;
  /** When this device first reached a later epoch of the group. */
  supersededAt?: number;
}

const expired = ({ supersededAt }: Kept) =>
  supersededAt !== undefined && Date.now() - supersededAt > secretGraceMs;

/** Where a group's epoch is: its generation and its epoch in it. */
export interface Place {
  g: number;
  e: number;
}

/** Whether a comes before b: an earlier generation, or an earlier epoch
 * of the same one. */
export const isBefore = (a: Place, b: Place) => a.g < b.g || (a.g === b.g && a.e < b.e);

/** Where a group's state is. */
export const placeOf = (state: ClientState): Place => ({
  g: mls.groupGeneration(state),
  e: Number(mls.epoch(state)),
});

const prefixOf = (use: mls.SecretUse, channelId = '') => `${use}Key:${channelId}`;

const keyOf = (use: mls.SecretUse, channelId: string, at: Place) =>
  `${prefixOf(use)}${mls.groupIdOf(channelId, at.g)}:${String(at.e)}`;

/** The generation and epoch of a channel's secret's key:
 * ballotKey:{channelId}:{e} for the first generation, ballotKey:
 * {channelId}#{g}:{e} for later ones (mls.groupIdOf); documentKey alike. */
function placeOfKey(prefix: string, key: string): Place | undefined {
  const m = /^(?:#(\d+))?:(\d+)$/.exec(key.slice(prefix.length));
  return m ? { g: Number(m[1] ?? 0), e: Number(m[2]) } : undefined;
}

/** Keeps the state's epoch's secrets, and marks or erases the channel's
 * earlier ones. A state of an earlier generation than one the device keeps
 * a secret of (an archived generation walked forward to read its messages)
 * gets none: a stolen store would otherwise open that generation's ballots
 * and documents anew, each with a fresh grace window. */
export async function keepEpochSecrets(store: Store, channelId: string, state: ClientState) {
  const at = placeOf(state);
  for (const use of uses) {
    const prefix = prefixOf(use, channelId);
    const kept = await store.keys(prefix);
    if (kept.some((k) => (placeOfKey(prefix, k)?.g ?? -1) > at.g)) return;
    const key = keyOf(use, channelId, at);
    const secret = toBase64(await mls.epochSecret(state, use));
    if ((await getJson<Kept>(store, key))?.secret !== secret)
      await putJson(store, key, { secret } satisfies Kept);
  }
  await sweepSecrets(store, channelId, at);
}

/** Marks every epoch of the channel's groups before `current` superseded
 * now (earlier generations whole, and the current one's earlier epochs),
 * and erases those superseded longer than the grace window. */
export async function sweepSecrets(store: Store, channelId: string, current: Place) {
  const now = Date.now();
  for (const prefix of uses.map((use) => prefixOf(use, channelId)))
    for (const key of await store.keys(prefix)) {
      const at = placeOfKey(prefix, key);
      if (!at || !isBefore(at, current)) continue;
      const kept = await getJson<Kept>(store, key);
      if (!kept) continue;
      if (kept.supersededAt === undefined)
        await putJson(store, key, { ...kept, supersededAt: now });
      else if (expired(kept)) await store.delete(key);
    }
}

/** Erases every channel's secrets superseded longer than the grace window,
 * as the engine starts: a channel nobody opens keeps none past it. Marking
 * happens as the device reaches a later epoch. */
export async function sweepEverySecret(store: Store) {
  for (const use of uses)
    for (const key of await store.keys(prefixOf(use))) {
      const kept = await getJson<Kept>(store, key);
      if (kept && expired(kept)) await store.delete(key);
    }
}

/** The secret of an epoch of the channel's groups, while its grace window
 * lasts: one no sweep came to yet is erased here, not used. */
export async function secretAt(store: Store, use: mls.SecretUse, channelId: string, at: Place) {
  const key = keyOf(use, channelId, at);
  const kept = await getJson<Kept>(store, key);
  if (!kept || !expired(kept)) return kept?.secret;
  await store.delete(key);
  return undefined;
}

/** The problem getEncryptionGroup answers whoever reads no such channel,
 * and nobody else: a channel without a group is no error. */
const notFound = problemType('not-found');

/** What get, the channel's group, answers; refused as no member of the
 * channel any more, the device first erases the channel's secrets: no
 * ballot or document of it is opened from here on. Any other failure
 * leaves them, a 404 of another type too, as they do not come back. */
export async function erasingOnLeave<T>(
  store: Store,
  channelId: string,
  get: () => Promise<T>,
): Promise<T> {
  try {
    return await get();
  } catch (e) {
    if (e instanceof Refused && e.type === notFound) await eraseSecrets(store, channelId);
    throw e;
  }
}

/** Erases every secret of a channel's groups: the device left. */
export async function eraseSecrets(store: Store, channelId: string) {
  for (const use of uses)
    for (const key of await store.keys(prefixOf(use, channelId))) await store.delete(key);
}

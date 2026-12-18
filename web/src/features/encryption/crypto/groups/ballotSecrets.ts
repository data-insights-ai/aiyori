// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The epochs' ballot secrets a device keeps (ADR 0038, "Polls, sealed"):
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

const prefix = (group: string) => `ballotKey:${group}:`;

/** Keeps the state's epoch's ballot secret, and marks or erases the
 * earlier ones of its group. */
export async function keepBallotSecret(store: Store, group: string, state: ClientState) {
  const epoch = Number(mls.epoch(state));
  const key = `${prefix(group)}${String(epoch)}`;
  const secret = toBase64(await mls.ballotSecret(state));
  const kept = await getJson<Kept>(store, key);
  if (kept?.secret !== secret) await putJson(store, key, { secret } satisfies Kept);
  await sweepBallotSecrets(store, group, epoch);
}

/** Marks the group's epochs before `current` superseded now, and erases
 * those superseded longer than the grace window. */
export async function sweepBallotSecrets(store: Store, group: string, current: number) {
  const now = Date.now();
  for (const key of await store.keys(prefix(group))) {
    if (Number(key.slice(prefix(group).length)) >= current) continue;
    const kept = await getJson<Kept>(store, key);
    if (!kept) continue;
    if (kept.supersededAt === undefined) await putJson(store, key, { ...kept, supersededAt: now });
    else if (now - kept.supersededAt > ballotGraceMs) await store.delete(key);
  }
}

/** The ballot secret of a group's epoch, while the device keeps it. */
export async function ballotSecretAt(store: Store, group: string, epoch: number) {
  return (await getJson<Kept>(store, `${prefix(group)}${String(epoch)}`))?.secret;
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

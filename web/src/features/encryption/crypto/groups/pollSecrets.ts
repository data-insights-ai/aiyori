// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The one epoch secret an anonymous sealed poll's ballots are sealed under
// (docs/explanation/documents-and-polls.md, "Anonymous ballots"): that of
// the poll's own epoch, as an epoch of the voter's own would tell voters
// apart. A device that opened the poll keeps it past its epoch's grace
// window, until the poll's result was there to count for a week.
import type { Place } from './place';
import { type Store, getJson, putJson } from '../store';

/** How long after its closing a poll can still be counted. */
const countableMs = 7 * 24 * 60 * 60_000;

/** A poll's secret, and the epoch it is of. */
interface Kept extends Place {
  secret: string;
  until: number;
}

const prefix = 'pollKey:';
const keyOf = (channelId: string, pollId = '') => `${prefix}${channelId}:${pollId}`;

/** Keeps a poll's secret until a week after it closes. */
export async function keepPollSecret(
  store: Store,
  channelId: string,
  poll: { id: string; closesAt: string },
  at: Place & { secret: string },
) {
  const until = Date.parse(poll.closesAt) + countableMs;
  if (until > Date.now())
    await putJson(store, keyOf(channelId, poll.id), { ...at, until } satisfies Kept);
}

/** A poll's secret; undefined where this device never had it or its time
 * is over. */
export async function pollSecret(store: Store, channelId: string, pollId: string) {
  const key = keyOf(channelId, pollId);
  const kept = await getJson<Kept>(store, key);
  if (!kept || kept.until > Date.now()) return kept;
  await store.delete(key);
  return undefined;
}

/** Erases the secrets whose time is over, as the engine starts. */
export async function sweepPollSecrets(store: Store) {
  for (const key of await store.keys(prefix)) {
    const kept = await getJson<Kept>(store, key);
    if (kept && kept.until <= Date.now()) await store.delete(key);
  }
}

/** Erases a channel's: the device left its group. */
export async function erasePollSecrets(store: Store, channelId: string) {
  for (const key of await store.keys(keyOf(channelId))) await store.delete(key);
}

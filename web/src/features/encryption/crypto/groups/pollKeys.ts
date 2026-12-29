// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a device keeps to vote in and count an anonymous sealed poll
// (docs/reference/anonymous-ballots.md): the secret its ballots are sealed
// under, the digest of the poll as this device opened it, and the result.
// Secret and digest come from the exporter secret of the poll's own epoch,
// as an epoch of the voter's own would tell voters apart, each by a key of
// its own: what is kept opens this poll and no other of its epoch. A
// device that opened the poll keeps them past the epoch's grace window,
// until the poll's result was there to count for a week.
import { fromBase64, toBase64 } from '../bytes';
import type { Payload } from '../payload';
import { type Store, getJson, putJson } from '../store';

/** How long after its closing a poll can still be counted. */
const countableMs = 7 * 24 * 60 * 60_000;

/** A poll's secret and digest, in base64. */
export interface PollKeys {
  secret: string;
  digest: string;
}

const prefix = 'pollKey:';
const keyOf = (channelId: string, pollId = '') => `${prefix}${channelId}:${pollId}`;

/** Where the poll's result is kept once this device counted it. */
export const resultKey = (channelId: string, pollId = '') =>
  `anonymousResult:${channelId}:${pollId}`;

async function hmac(key: Uint8Array, text: string): Promise<Uint8Array> {
  const algorithm = { name: 'HMAC', hash: 'SHA-256' };
  const k = await crypto.subtle.importKey('raw', new Uint8Array(key), algorithm, false, ['sign']);
  return new Uint8Array(await crypto.subtle.sign('HMAC', k, new TextEncoder().encode(text)));
}

/** The keys of an anonymous poll sealed in an epoch with this exporter
 * secret. The digest covers all a member votes by, so members who were
 * shown different polls have different ones. It is keyed, as the server
 * sees it and could otherwise try likely questions. */
export async function pollKeysOf(epochSecret: string, payload: Payload): Promise<PollKeys> {
  const { channelId, id, text, poll } = payload;
  if (!poll?.anonymous) throw new Error('no anonymous poll');
  const exported = fromBase64(epochSecret);
  const { publicKey, votes, closesAt } = poll.anonymous;
  const content = JSON.stringify([text, poll.options, poll.multiple, publicKey, votes, closesAt]);
  const digestKey = await hmac(exported, `aiyori anonymous poll digest\n${channelId}\n${id}`);
  return {
    secret: toBase64(await hmac(exported, `aiyori anonymous poll secret\n${channelId}\n${id}`)),
    digest: toBase64(await hmac(digestKey, content)),
  };
}

interface Kept extends PollKeys {
  until: number;
}

/** Keeps a poll's keys until a week after it closes. */
export async function keepPollKeys(
  store: Store,
  channelId: string,
  poll: { id: string; closesAt: string },
  keys: PollKeys,
) {
  const until = Date.parse(poll.closesAt) + countableMs;
  if (until > Date.now())
    await putJson(store, keyOf(channelId, poll.id), { ...keys, until } satisfies Kept);
}

/** A poll's keys; undefined where this device never had them or their time
 * is over. */
export async function pollKeys(
  store: Store,
  channelId: string,
  pollId: string,
): Promise<PollKeys | undefined> {
  const key = keyOf(channelId, pollId);
  const kept = await getJson<Kept>(store, key);
  if (!kept || kept.until > Date.now()) return kept;
  await store.delete(key);
  return undefined;
}

/** Erases the keys whose time is over, as the engine starts. */
export async function sweepPollKeys(store: Store) {
  for (const key of await store.keys(prefix)) {
    const kept = await getJson<Kept>(store, key);
    if (kept && kept.until <= Date.now()) await store.delete(key);
  }
}

/** Erases a channel's keys and results: the device left its group. */
export async function erasePolls(store: Store, channelId: string) {
  for (const of of [keyOf(channelId), resultKey(channelId)])
    for (const key of await store.keys(of)) await store.delete(key);
}

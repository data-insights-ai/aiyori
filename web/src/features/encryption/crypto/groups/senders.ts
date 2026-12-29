// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Who sealed something in a channel's group: the leaf it was sealed by,
// in its epoch, as this device kept it (GroupStates.record), never whom
// the server names. Messages, ballots and
// documents all take their sender from here.
import type { ClientState } from 'ts-mls';

import { fromBase64 } from '../bytes';
import * as mls from '../mls';
import type { Sender } from '../payload';
import { type Store, getJson } from '../store';
import type { ChannelTrust } from '../trust';
import type { Place } from './place';

/** Epochs recorded before v0.5.0 lack the key. */
type Owner = { leaf: number; userId: string; deviceId: string; signatureKey?: string };

/** What the device trusts and its group's current state, if it holds one;
 * held is a state that may still know the key of an epoch kept without. */
interface Now {
  trust: ChannelTrust;
  state: ClientState | undefined;
  held?: ClientState;
}

/** The signature keys a member's trusted devices had in an epoch: what
 * says only whose it is, no leaf, is checked by them. */
export async function memberAt(
  store: Store,
  channelId: string,
  now: Now,
  at: Place & { userId: string },
): Promise<Uint8Array[]> {
  const epoch = `${mls.groupIdOf(channelId, at.g)}:${String(at.e)}`;
  const owners = (await getJson<Owner[]>(store, `leaves:${epoch}`)) ?? [];
  const keys: Uint8Array[] = [];
  for (const { leaf } of owners.filter((o) => o.userId === at.userId)) {
    const from = await senderAt(store, channelId, now, { ...at, l: leaf });
    if (from && from !== 'none' && from.sender.verified) keys.push(from.signatureKey);
  }
  return keys;
}

/** The sender at a leaf in an epoch, with the leaf's signature key;
 * undefined for an epoch this device kept nothing of or a leaf whose key
 * it does not know, and none for a leaf that is no member's. verified:
 * trusted then, and in the group by a member's add then. Epochs count anew in
 * each generation: an earlier one's sender is judged by that one's record. */
export async function senderAt(
  store: Store,
  channelId: string,
  { trust, state, held }: Now,
  at: Place & { l: number },
): Promise<{ sender: Sender; signatureKey: Uint8Array } | 'none' | undefined> {
  const group = mls.groupIdOf(channelId, at.g);
  const epoch = `${group}:${String(at.e)}`;
  const owner = (await getJson<Owner[]>(store, `leaves:${epoch}`))?.find((o) => o.leaf === at.l);
  const signatureKey = owner?.signatureKey
    ? fromBase64(owner.signatureKey)
    : held && mls.leavesAt(held, at.e).find((l) => l.leaf === at.l)?.signatureKey;
  if (!owner || !signatureKey) return undefined;
  const { userId, deviceId } = owner;
  const current = state !== undefined && mls.groupGeneration(state) === at.g;
  const leaf = { userId, deviceId, signatureKey };
  const standing = current ? trust.leaf(leaf, at.e) : await trust.earlier(group, leaf, at.e);
  if (standing === 'none') return 'none';
  const people = await getJson<string[]>(store, `peopleAt:${epoch}`);
  const verified = standing === 'trusted' && (people?.includes(userId) ?? false);
  return { sender: { userId, deviceId, verified }, signatureKey };
}

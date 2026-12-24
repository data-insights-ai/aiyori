// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Who sat at a leaf of a channel's group in an epoch, and whether this
// device trusts them for it: what a sealed ballot's or document's sender is
// taken from, never whom the server names.
import { fromBase64 } from '../bytes';
import * as mls from '../mls';
import type { Sender } from '../payload';
import { type Store, getJson } from '../store';
import type { Place } from './epochSecrets';
import type { Synced } from './membership';

/** The device at a leaf, as this device kept it for that epoch
 * (GroupStates.record). */
type Owner = { leaf: number; userId: string; deviceId: string; signatureKey?: string };

/** The sender at a leaf in an epoch with their signature key; undefined
 * for an epoch this device kept nothing of. verified: trusted then, and in
 * the group by a member's add then; an earlier generation's sender only
 * while trusted now. */
export async function senderAt(
  store: Store,
  channelId: string,
  { trust, state }: Synced,
  at: Place & { l: number },
): Promise<{ sender: Sender; signatureKey: Uint8Array } | undefined> {
  const epoch = `${mls.groupIdOf(channelId, at.g)}:${String(at.e)}`;
  const owner = (await getJson<Owner[]>(store, `leaves:${epoch}`))?.find((o) => o.leaf === at.l);
  if (!owner?.signatureKey) return undefined;
  const people = await getJson<string[]>(store, `peopleAt:${epoch}`);
  const { userId, deviceId } = owner;
  const earlier = at.g !== mls.groupGeneration(state);
  const valid = earlier
    ? trust.current.get(deviceId)?.userId === userId
    : trust.validAt(deviceId, userId, at.e);
  const verified = valid && (people?.includes(userId) ?? false);
  return { sender: { userId, deviceId, verified }, signatureKey: fromBase64(owner.signatureKey) };
}

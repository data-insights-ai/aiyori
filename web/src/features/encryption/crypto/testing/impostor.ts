// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A lying server's hand in a channel's group, for the attack tests: it
// lists any bytes as the next commit, joins a leaf that names a person's
// device but signs with a key of its own, and posts what that leaf seals.
import { type ClientState, unsafeTestingAuthenticationService } from 'ts-mls';

import { uuidV7 } from '../bytes';
import * as mls from '../mls';
import { credentialOwner } from '../mls/wire';
import { encodePayload } from '../payload';
import type { World, person } from '.';

/** MLS as whoever breaks the rules runs it: any credential will do. */
export const anyone = () => mls.contextOf(unsafeTestingAuthenticationService);

/** The server lists bytes as the group's next commit, with a GroupInfo
 * (the group's as it was, when none is given). */
export function slip(
  w: World,
  channelId: string,
  commit: Uint8Array,
  by: { deviceId?: string; groupInfo?: Uint8Array } = {},
) {
  const g = w.groups.get(channelId);
  if (!g) throw new Error('no group');
  const deviceId = by.deviceId ?? crypto.randomUUID();
  const userId = w.devices.get(deviceId)?.userId ?? crypto.randomUUID();
  const groupInfo = by.groupInfo ?? g.groupInfo;
  g.commits.push({
    epoch: g.epoch,
    deviceId,
    userId,
    commit,
    groupInfo,
    added: [],
    removed: [],
    welcomes: [],
  });
  g.epoch += 1;
  g.groupInfo = groupInfo;
}

type Someone = Awaited<ReturnType<typeof person>>;

/** A device in the group commits what the rules forbid, and the server
 * lists it as a commit that adds and removes nobody. */
async function commitAsMember(
  w: World,
  by: Someone,
  channelId: string,
  change: { add?: Uint8Array[]; remove?: (l: mls.Leaf) => boolean },
) {
  const stored = await by.store.get(`group:${channelId}`);
  if (!stored) throw new Error('the member is not in the group');
  const state = mls.decodeState(stored);
  const out = mls.leaves(state).filter((l) => change.remove?.(l));
  const made = await mls.commit(
    await anyone(),
    state,
    change.add ?? [],
    out.map((l) => l.leaf),
  );
  slip(w, channelId, made.commit, {
    deviceId: by.device.device.deviceId,
    groupInfo: made.groupInfo,
  });
}

/** A member commits another person's devices out in silence. */
export const evict = (w: World, by: Someone, channelId: string, userId: string) =>
  commitAsMember(w, by, channelId, { remove: (l) => l.userId === userId });

/** A device in the group adds a person's device in silence, whatever its
 * own person still is in the channel. */
export const smuggle = (w: World, by: Someone, channelId: string, who: Someone) =>
  commitAsMember(w, by, channelId, {
    add: (w.packages.get(who.device.device.deviceId) ?? []).slice(0, 1),
  });

/** A leaf that names a device whose key it does not hold. */
export interface Impostor {
  state: ClientState;
  keys: mls.DeviceKeys;
}

/** Joins a leaf naming the device, with a key of its own, beside the
 * device's own leaf or in its place. */
export async function impostor(
  w: World,
  channelId: string,
  named: { userId: string; deviceId: string },
  where: 'beside' | 'inPlace' = 'beside',
): Promise<Impostor> {
  const g = w.groups.get(channelId);
  if (!g) throw new Error('no group');
  const pair = await (await mls.ciphersuite()).signature.keygen();
  const keys = { userId: named.userId, deviceId: named.deviceId, ...pair };
  const ctx = await anyone();
  const names = (c: Parameters<typeof credentialOwner>[0]) => credentialOwner(c)?.deviceId;
  const made = await mls.joinExternally(
    {
      ...ctx,
      clientConfig: {
        ...ctx.clientConfig,
        keyPackageEqualityConfig: {
          compareKeyPackages: () => false,
          compareKeyPackageToLeafNode: (kp, leaf) =>
            where === 'inPlace' && names(kp.leafNode.credential) === names(leaf.credential),
        },
      },
    } as typeof ctx,
    keys,
    g.groupInfo,
  );
  slip(w, channelId, made.commit, { deviceId: named.deviceId, groupInfo: made.groupInfo });
  return { state: made.state, keys };
}

/** Posts a message the leaf at state seals, listed under authorId; its id. */
export async function postAs(
  w: World,
  channelId: string,
  state: ClientState,
  m: { authorId: string; text: string; files?: { attachmentId: string; key: string }[] },
) {
  const id = uuidV7();
  const files = (m.files ?? []).map((f) => ({ ...f, name: 'f', type: 'text/plain', size: 1 }));
  const sealed = await mls.encrypt(
    await anyone(),
    state,
    encodePayload({ v: 2, id, channelId, threadRootId: null, seq: 1000, text: m.text, files }),
  );
  const { ciphertext } = sealed;
  w.messages.push({
    id,
    channelId,
    authorId: m.authorId,
    ciphertext,
    epoch: Number(mls.epoch(state)),
  });
  return { id, state: sealed.state };
}

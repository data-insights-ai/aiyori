// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Taking a device's welcome into a channel's group (membership.ts).
import type { ClientState, MlsContext } from 'ts-mls';

import { sameBytes } from '../bytes';
import type { Known } from '../trust';
import * as mls from '../mls';
import type { Packages } from '../mls';
import type { Server } from '../server';
import { trustedLeaf } from '../trust';

/** A group joined by a welcome, and the member's leaf that made it. */
export interface Welcomed {
  state: ClientState;
  welcomer: mls.Leaf | undefined;
}

/** The people of a group a welcome joined. A device that knew none takes
 * the tree's: an honest member commits no stranger in (admit). One that
 * knew the channel's people before (let in again) keeps its own, unless
 * the welcome's maker is a device it trusts now of a person in them: that
 * member vouches for the tree, also for a device let in again while this
 * one was out. Any other maker, a device of someone who left or one the
 * server forked back in, vouches for nothing, and its tree's newcomers
 * are strangers, committed out before this device writes. */
export function peopleOf(joined: Welcomed, known: Set<string>, current: Known): string[] {
  const tree = mls.leaves(joined.state).map((l) => l.userId);
  if (known.size === 0) return tree;
  const by = joined.welcomer;
  return by && trustedLeaf(current, known, by) ? tree : [...known];
}

/** The group a welcome for the channel's current generation joins, unless `wait` says to keep
 * the welcome (and its KeyPackage) for later. The server says which
 * channel a welcome is for; the group it joins says it for sure, and one
 * for another channel is dropped. */
export async function welcomed(
  server: Server,
  packages: Packages,
  deviceId: string,
  to: {
    ctx: MlsContext;
    channelId: string;
    generation: number;
    wait: (joined: ClientState) => boolean;
  },
): Promise<Welcomed | undefined> {
  let state: Welcomed | undefined;
  for (const w of await server.welcomes(deviceId)) {
    if (w.channelId !== to.channelId) continue;
    const kp = await packages.find(mls.welcomeRefs(w.welcome));
    if (kp && !state) {
      const joined = await mls.joinByWelcome(to.ctx, w.welcome, kp).catch(() => undefined);
      const ours =
        joined &&
        mls.groupChannel(joined.state) === to.channelId &&
        mls.groupGeneration(joined.state) === to.generation
          ? joined
          : undefined;
      if (ours && to.wait(ours.state)) return undefined;
      await packages.used(kp);
      state = ours && {
        state: ours.state,
        welcomer: mls
          .leaves(ours.state)
          .find((l) => ours.signer !== undefined && sameBytes(l.signatureKey, ours.signer)),
      };
    }
    await server.deleteWelcome(deviceId, w.id);
  }
  return state;
}

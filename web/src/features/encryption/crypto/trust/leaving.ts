// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How long a device counts whose trust ends. One its owner's key revoked, or
// whose owner's key changed, ends with the epoch before. One whose owner only
// left the channel sealed honestly for as long as it sat in the group: it
// counts until a member's commit takes it out.
import type { Known } from './identity';

/** A device of a channel's group as this client verified it. */
export interface Seen {
  userId: string;
  signatureKey: string;
  /** Trusted now. */
  current: boolean;
  /** The last epoch it was trusted in. */
  through: number;
  /** Its owner only left: the epoch the group was in then, up to which it
   * stays trusted in the epochs this device still has to follow. */
  until?: number | undefined;
  /** Its owner's pinned identity key it was trusted under: once another
   * device of the reader replaces that pin (an accepted key change, from
   * the key backup), the device's trust ends as on a revocation. */
  pin: string | undefined;
}

/** A device whose owner left, with epochs this device has yet to follow. */
export interface Leaving {
  deviceId: string;
  userId: string;
  signatureKey: string;
  through: number;
  until: number;
  /** It sat in the group through this epoch. */
  stayed: (through: number) => Promise<void>;
}

/** Ends the trust in the devices not current now, never past the epoch this
 * device reached. intact: its owner's key stands and did not revoke it. */
export function endTrust(
  seen: Record<string, Seen>,
  current: Known,
  roster: {
    epoch: number;
    reached: number;
    intact: (s: Seen) => boolean;
    member: (userId: string) => boolean;
  },
) {
  const { epoch, reached, intact, member } = roster;
  for (const [id, s] of Object.entries(seen)) {
    const now = current.get(id);
    const sound = intact(s);
    const same = sound && now?.userId === s.userId && now.signatureKey === s.signatureKey;
    if (s.current && !same) {
      const left = sound && !member(s.userId);
      s.through = Math.min(left ? epoch : epoch - 1, reached);
      s.until = left ? epoch : undefined;
    }
    if (!sound) s.until = undefined;
    s.current = false;
  }
}

export const leavingOf = (seen: Record<string, Seen>, save: () => Promise<void>): Leaving[] =>
  Object.entries(seen).flatMap(([deviceId, s]) => {
    const { userId, signatureKey, through, until } = s;
    if (s.current || until === undefined || through >= until) return [];
    const stayed = (to: number) => {
      s.through = to;
      return save();
    };
    return [{ deviceId, userId, signatureKey, through, until, stayed }];
  });

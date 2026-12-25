// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How long a device counts whose trust ends. One its owner's key revoked, or
// whose owner's key changed, ends with the epoch before. One whose owner only
// left the channel sealed honestly for as long as it sat in the group: it
// counts until a member's commit takes it out, or its owner's key revokes it.
import type { Known } from './identity';
import type { Seen } from './leaf';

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
    // A server may once claim an epoch the group never had: every later
    // claim bounds it, so the lie gives no more than hiding the leave would.
    if (s.until !== undefined) s.until = Math.min(s.until, epoch);
    // Revoked, or under a changed key, after its owner left: when that was
    // the server does not say, so it loses the epoch the leave gave it.
    if (!sound && s.until !== undefined) {
      s.through = Math.min(s.through, s.until - 1);
      s.until = undefined;
    }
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

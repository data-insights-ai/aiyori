// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a leaf of a channel's group is to this device. MLS checks that a
// leaf signs with the key it carries, not whose key that is: any leaf may
// name any device. So a leaf counts as the device it names only with the
// key that device was certified with, and every question of trust in a
// leaf is asked here, of the leaf with its key, never of a device id.
import { toBase64 } from '../bytes';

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

/** A leaf as its group holds it: the device it names, and its key. */
export interface LeafKey {
  userId: string;
  deviceId: string;
  signatureKey: Uint8Array;
}

/** trusted: the device it names, trusted in the epoch asked for.
 * untrusted: that device, not trusted then, or one this client can say
 * nothing of (its owner left, or their changed key is not accepted).
 * none: no device of the person it names. */
export type Standing = 'trusted' | 'untrusted' | 'none';

/** Whose devices a roster settles: the members it lists under their pinned
 * identity key, and the keys ("user:key") that identity key revoked. A
 * key of such a member it neither certifies nor revokes is not theirs. */
export interface Settled {
  people: ReadonlySet<string>;
  revoked: ReadonlySet<string>;
}

/** What a leaf is in an epoch, or now when none is given. */
export function standing(
  seen: Record<string, Seen>,
  settled: Settled,
  l: LeafKey,
  epoch = Number.POSITIVE_INFINITY,
): Standing {
  const key = toBase64(l.signatureKey);
  const device = Object.hasOwn(seen, l.deviceId) ? seen[l.deviceId] : undefined;
  if (device) {
    if (device.userId !== l.userId || device.signatureKey !== key) return 'none';
    return device.current || device.through >= epoch ? 'trusted' : 'untrusted';
  }
  const theirs = !settled.people.has(l.userId) || settled.revoked.has(`${l.userId}:${key}`);
  return theirs ? 'untrusted' : 'none';
}

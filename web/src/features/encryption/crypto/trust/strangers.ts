// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Which leaves of a group a device trusts now: a device it verified, with
// its key, of a person in the group by a member's add. Any other is a
// stranger, which the device commits out before it writes.
import type { ClientState } from 'ts-mls';

import { toBase64 } from '../bytes';
import type { Known } from './identity';
import * as mls from '../mls';

/** Whether the group holds a leaf this client does not trust now. */
export const holdsStrangers = (synced: {
  state: ClientState;
  trust: { current: Known };
  people: Set<string>;
}) => mls.leaves(synced.state).some((l) => !trustedLeaf(synced.trust.current, synced.people, l));

/** Whether a leaf (or KeyPackage) is a device trusted now, with its key,
 * of a person in the group. */
export function trustedLeaf(
  current: Known,
  people: Set<string>,
  l: { userId: string; deviceId: string; signatureKey: Uint8Array },
) {
  const d = current.get(l.deviceId);
  return (
    d?.userId === l.userId && d.signatureKey === toBase64(l.signatureKey) && people.has(l.userId)
  );
}

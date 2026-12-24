// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The leaves of a group's tree: the device each names and the key it signs
// with. MLS does not say the two belong together (trust/leaf.ts does).
import type { ClientState } from 'ts-mls';

import { credentialOwner } from './wire';

/** A leaf of a group: its index and the device it names. */
export interface Leaf {
  leaf: number;
  userId: string;
  deviceId: string;
  signatureKey: Uint8Array;
}

/** The group's leaves: index and who each names. */
export const leaves = (state: ClientState) => leavesOf(state.ratchetTree);

/** The leaves of an epoch the state still opens messages of. */
export const leavesAt = (state: ClientState, at: number) =>
  state.groupContext.epoch === BigInt(at)
    ? leaves(state)
    : leavesOf(state.historicalReceiverData.get(BigInt(at))?.ratchetTree ?? []);

function leavesOf(tree: ClientState['ratchetTree']) {
  const out: Leaf[] = [];
  tree.forEach((node, i) => {
    if (i % 2 !== 0 || node?.nodeType !== 1) return;
    const who = credentialOwner(node.leaf.credential);
    if (who) out.push({ leaf: i / 2, ...who, signatureKey: node.leaf.signaturePublicKey });
  });
  return out;
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a sealed poll's ballots take of the group's epoch (ballots.ts): a
// secret from the MLS exporter, which every member of the epoch derives
// alike and which uses no sender's message ratchet, and the leaf's
// signature key to sign with and check by.
import { type ClientState, mlsExporter } from 'ts-mls';

import { ciphersuite } from './mls';

/** The epoch's secret for ballots: MLS-Exporter("aiyori ballot", "", 32)
 * (RFC 9420, 8.5). */
export async function ballotSecret(state: ClientState): Promise<Uint8Array> {
  const label = 'aiyori ballot';
  const { exporterSecret } = state.keySchedule;
  return mlsExporter(exporterSecret, label, new Uint8Array(), 32, await ciphersuite());
}

/** Signs with a device's MLS signature key. Not SignWithLabel (RFC 9420,
 * 5.1.2): ts-mls 2.0.0 does not export it. The signed bytes start with
 * "aiyori ballot\n" (seal.ts), which no MLS signed structure does, so a
 * ballot's signature cannot pass for one of MLS's, nor one of MLS's for
 * a ballot's. */
export async function signWith(signKey: Uint8Array, data: Uint8Array): Promise<Uint8Array> {
  return (await ciphersuite()).signature.sign(signKey, data);
}

/** Whether a leaf's signature key signed the data. */
export async function signedBy(
  publicKey: Uint8Array,
  data: Uint8Array,
  signature: Uint8Array,
): Promise<boolean> {
  return (await ciphersuite()).signature.verify(publicKey, data, signature).catch(() => false);
}

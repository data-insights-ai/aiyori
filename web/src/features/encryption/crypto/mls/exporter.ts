// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What sealed ballots and sealed documents take of the group's epoch
// (ballots/, documents/): a secret each from the MLS exporter, which every
// member of the epoch derives alike and which uses no sender's message
// ratchet, and the leaf's signature key to sign with and check by.
import { type ClientState, mlsExporter } from 'ts-mls';

import { ciphersuite } from './mls';

/** What an epoch's secret is for; each has one of its own. */
export type SecretUse = 'ballot' | 'document' | 'anonymous ballot';

/** The epoch's secret for a use: MLS-Exporter("aiyori " + use, "", 32)
 * (RFC 9420, 8.5). */
export async function epochSecret(state: ClientState, use: SecretUse): Promise<Uint8Array> {
  const { exporterSecret } = state.keySchedule;
  return mlsExporter(exporterSecret, `aiyori ${use}`, new Uint8Array(), 32, await ciphersuite());
}

/** Signs with a device's MLS signature key. Not SignWithLabel (RFC 9420,
 * 5.1.2): ts-mls 2.0.0 does not export it. The signed bytes start with a line
 * that says what they are, "aiyori ballot\n", "aiyori document\n" or
 * "aiyori ballot token request\n", which no MLS signed structure does, so
 * none of these signatures passes for one of MLS's or of another kind, nor
 * one of MLS's for theirs. */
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

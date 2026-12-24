// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a sealed poll's ballot is sealed (docs/explanation/documents-and-polls.md, "Polls, sealed"): under
// the epoch's ballot secret and signed by the voting device's leaf
// (underSecret.ts). A ballot that is a message (or the other way round)
// opens as neither and spends no key.
import { type Place, placeOf } from '../groups';
import * as mls from '../mls';
import { type Seal, isSealedBy, openUnder, sealUnder } from '../underSecret';

/** The ballot as the server stores it: where it was sealed (the group's
 * generation and epoch, the voter's leaf) and its seal over all of it. */
export interface Envelope extends Place, Seal {
  v: 1;
  l: number;
}

/** What a ballot is bound to: the channel and where it was sealed. */
const place = (channelId: string, env: Pick<Envelope, 'g' | 'e' | 'l'>) =>
  `aiyori ballot\n${channelId}\n${String(env.g)}\n${String(env.e)}\n${String(env.l)}`;

/** Seals a ballot's plaintext as the device at leaf, in the state's
 * epoch. */
export async function seal(
  channelId: string,
  state: Parameters<typeof mls.epochSecret>[0],
  device: { leaf: number; signKey: Uint8Array },
  plain: Uint8Array,
): Promise<{ bytes: Uint8Array; epoch: number }> {
  const at = { ...placeOf(state), l: device.leaf };
  const secret = await mls.epochSecret(state, 'ballot');
  const sealed = await sealUnder(secret, device.signKey, place(channelId, at), plain);
  const env: Envelope = { v: 1, ...at, ...sealed };
  return { bytes: new TextEncoder().encode(JSON.stringify(env)), epoch: at.e };
}

/** The envelope of stored bytes; undefined for bytes that are none (a
 * message's MLS ciphertext, say). */
export function envelopeOf(bytes: Uint8Array): Envelope | undefined {
  try {
    const e = JSON.parse(new TextDecoder().decode(bytes)) as Partial<Envelope>;
    const ints = [e.g, e.e, e.l].every((x) => Number.isSafeInteger(x) && (x ?? -1) >= 0);
    const texts = [e.n, e.c, e.s].every((x) => typeof x === 'string');
    return e.v === 1 && ints && texts ? (e as Envelope) : undefined;
  } catch {
    return undefined;
  }
}

/** The plaintext of an envelope, checked against the signature key of
 * the leaf it names and opened with its epoch's secret; undefined when
 * the signature or the ciphertext does not hold. */
export async function unseal(
  channelId: string,
  env: Envelope,
  keys: { secret: Uint8Array; signatureKey: Uint8Array },
): Promise<Uint8Array | undefined> {
  const bound = place(channelId, env);
  if (!(await isSealedBy(keys.signatureKey, bound, env))) return undefined;
  return openUnder(keys.secret, bound, env);
}

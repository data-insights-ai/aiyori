// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Sealing under an epoch's exporter secret, as ballots and documents do
// (docs/explanation/documents-and-polls.md, "Polls, sealed" and "Documents,
// sealed"): AES-256-GCM bound to where the thing belongs, and the leaf's
// signature over that, the nonce and the ciphertext. It uses no sender's
// message ratchet, so a device opens it whenever it lists it, however many
// messages its sender wrote since.
import { fromBase64, toBase64 } from '../bytes';
import { signedBy, signWith } from './exporter';

/** What is sealed: the nonce, the ciphertext and the leaf's signature,
 * each in base64. */
export interface Seal {
  n: string;
  c: string;
  s: string;
}

const encoder = new TextEncoder();

const aesKey = (secret: Uint8Array, usage: KeyUsage) =>
  crypto.subtle.importKey('raw', new Uint8Array(secret), 'AES-GCM', false, [usage]);

const signed = (place: string, { n, c }: Pick<Seal, 'n' | 'c'>) =>
  encoder.encode(`${place}\n${n}\n${c}`);

/** Seals plaintext bound to its place, a text whose first line says what
 * it is. */
export async function sealUnder(
  secret: Uint8Array,
  signKey: Uint8Array,
  place: string,
  plain: Uint8Array,
): Promise<Seal> {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const ct = await crypto.subtle.encrypt(
    { name: 'AES-GCM', iv, additionalData: encoder.encode(place) },
    await aesKey(secret, 'encrypt'),
    new Uint8Array(plain),
  );
  const body = { n: toBase64(iv), c: toBase64(new Uint8Array(ct)) };
  return { ...body, s: toBase64(await signWith(signKey, signed(place, body))) };
}

/** Whether the leaf with this signature key sealed it for this place. */
export async function isSealedBy(signatureKey: Uint8Array, place: string, seal: Seal) {
  try {
    return await signedBy(signatureKey, signed(place, seal), fromBase64(seal.s));
  } catch {
    return false; // no base64
  }
}

/** The plaintext of a seal; undefined when it does not open. */
export async function openUnder(
  secret: Uint8Array,
  place: string,
  { n, c }: Seal,
): Promise<Uint8Array | undefined> {
  try {
    const plain = await crypto.subtle.decrypt(
      { name: 'AES-GCM', iv: fromBase64(n), additionalData: encoder.encode(place) },
      await aesKey(secret, 'decrypt'),
      fromBase64(c),
    );
    return new Uint8Array(plain);
  } catch {
    return undefined;
  }
}

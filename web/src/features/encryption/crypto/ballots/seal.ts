// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a sealed poll's ballot is sealed (docs/explanation/documents-and-polls.md, "Polls, sealed"): under
// the epoch's ballot secret (an MLS exporter value) with AES-256-GCM, and
// signed by the voting device's leaf. It uses no sender's message ratchet,
// so a device opens a ballot whenever it lists it, however many messages
// its sender wrote since, and a ballot that is a message (or the other
// way round) opens as neither and spends no key.
import { fromBase64, toBase64 } from '../bytes';
import * as mls from '../mls';

/** The ballot as the server stores it: where it was sealed (the group's
 * generation and epoch, the voter's leaf), the nonce, the ciphertext and
 * the leaf's signature over all of it. */
export interface Envelope {
  v: 1;
  g: number;
  e: number;
  l: number;
  n: string;
  c: string;
  s: string;
}

const encoder = new TextEncoder();

/** Stored bytes' SHA-256 in base64: what a device keeps a ballot by. */
export async function digestOf(bytes: Uint8Array): Promise<string> {
  return toBase64(new Uint8Array(await crypto.subtle.digest('SHA-256', new Uint8Array(bytes))));
}

/** What a ballot is bound to: the channel and where it was sealed. */
const place = (channelId: string, env: Pick<Envelope, 'g' | 'e' | 'l'>) =>
  `aiyori ballot\n${channelId}\n${String(env.g)}\n${String(env.e)}\n${String(env.l)}`;

const header = (channelId: string, env: Pick<Envelope, 'g' | 'e' | 'l'>) =>
  encoder.encode(place(channelId, env));

/** What the leaf signs: the place, the nonce and the ciphertext. */
const signed = (channelId: string, env: Omit<Envelope, 's' | 'v'>) =>
  encoder.encode(`${place(channelId, env)}\n${env.n}\n${env.c}`);

const aesKey = (secret: Uint8Array, usage: KeyUsage) =>
  crypto.subtle.importKey('raw', new Uint8Array(secret), 'AES-GCM', false, [usage]);

/** Seals a ballot's plaintext as the device at leaf, in the state's
 * epoch. */
export async function seal(
  channelId: string,
  state: Parameters<typeof mls.ballotSecret>[0],
  device: { leaf: number; signKey: Uint8Array },
  plain: Uint8Array,
): Promise<{ bytes: Uint8Array; epoch: number }> {
  const at = { g: mls.groupGeneration(state), e: Number(mls.epoch(state)), l: device.leaf };
  const nonce = crypto.getRandomValues(new Uint8Array(12));
  const key = await aesKey(await mls.ballotSecret(state), 'encrypt');
  const ct = new Uint8Array(
    await crypto.subtle.encrypt(
      { name: 'AES-GCM', iv: nonce, additionalData: header(channelId, at) },
      key,
      new Uint8Array(plain),
    ),
  );
  const body = { ...at, n: toBase64(nonce), c: toBase64(ct) };
  const s = toBase64(await mls.signWith(device.signKey, signed(channelId, body)));
  const env: Envelope = { v: 1, ...body, s };
  return { bytes: encoder.encode(JSON.stringify(env)), epoch: at.e };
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
  try {
    const ok = await mls.signedBy(keys.signatureKey, signed(channelId, env), fromBase64(env.s));
    if (!ok) return undefined;
    const key = await aesKey(keys.secret, 'decrypt');
    return new Uint8Array(
      await crypto.subtle.decrypt(
        { name: 'AES-GCM', iv: fromBase64(env.n), additionalData: header(channelId, env) },
        key,
        fromBase64(env.c),
      ),
    );
  } catch {
    return undefined;
  }
}

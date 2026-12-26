// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The token an anonymous ballot carries: the poll's key signs it without
// seeing it (RFC 9474, RSABSSA-SHA384-PSS-Randomized, by
// @cloudflare/blindrsa-ts), and it is good for one voter key and one poll.
// internal/chat/polls/blind is the server's side of the same texts.
import { RSABSSA } from '@cloudflare/blindrsa-ts';

import { fromBase64, toBase64 } from '../bytes';

const suite = RSABSSA.SHA384.PSS.Randomized();

/** The only key a device takes a token of: 3072 bits, e = 65537. */
const bits = 3072;
const exponent = '65537';

/** Bytes the signer's randomizer puts before the message (RFC 9474, 4.1). */
const randomizerLength = 32;

/** The poll's public key (SubjectPublicKeyInfo, base64); undefined for
 * anything but the one kind of key every poll has, as a key of a size or
 * exponent of its own could mark who holds it. */
export async function keyOf(publicKey: string): Promise<CryptoKey | undefined> {
  try {
    const key = await crypto.subtle.importKey(
      'spki',
      fromBase64(publicKey),
      { name: 'RSA-PSS', hash: 'SHA-384' },
      true,
      ['verify'],
    );
    const { modulusLength, publicExponent } = key.algorithm as RsaHashedKeyAlgorithm;
    const e = publicExponent.reduce((n, byte) => n * 256n + BigInt(byte), 0n);
    return modulusLength === bits && String(e) === exponent ? key : undefined;
  } catch {
    return undefined;
  }
}

const message = (pollId: string, key: string) =>
  new TextEncoder().encode(`aiyori ballot token\n${pollId}\n${key}`);

/** What a voter keeps between asking for a token and getting it. */
export interface Asked {
  randomizer: string;
  blinded: string;
  /** Undoes the blinding; with it and blinded, the token's request is
   * known. */
  inv: string;
}

/** Blinds the token of a voter's key (base64) for a poll. */
export async function ask(publicKey: CryptoKey, pollId: string, key: string): Promise<Asked> {
  const prepared = suite.prepare(message(pollId, key));
  const { blindedMsg, inv } = await suite.blind(publicKey, prepared);
  return {
    randomizer: toBase64(prepared.slice(0, randomizerLength)),
    blinded: toBase64(blindedMsg),
    inv: toBase64(inv),
  };
}

const preparedOf = (pollId: string, key: string, randomizer: string) => {
  const text = message(pollId, key);
  const head = fromBase64(randomizer);
  const out = new Uint8Array(head.length + text.length);
  out.set(head);
  out.set(text, head.length);
  return out;
};

/** The token of the server's blind signature; it throws for one that is
 * not the poll key's over what was asked. */
export async function unblind(
  publicKey: CryptoKey,
  { pollId, key }: { pollId: string; key: string },
  asked: Asked,
  blindSignature: string,
): Promise<string> {
  const token = await suite.finalize(
    publicKey,
    preparedOf(pollId, key, asked.randomizer),
    fromBase64(blindSignature),
    fromBase64(asked.inv),
  );
  return toBase64(token);
}

/** Whether the poll's key signed this token of a voter's key. */
export async function isToken(
  publicKey: CryptoKey,
  { pollId, key }: { pollId: string; key: string },
  t: { randomizer: string; token: string },
): Promise<boolean> {
  try {
    if (fromBase64(t.randomizer).length !== randomizerLength) return false;
    const prepared = preparedOf(pollId, key, t.randomizer);
    return await suite.verify(publicKey, fromBase64(t.token), prepared);
  } catch {
    return false; // no base64
  }
}

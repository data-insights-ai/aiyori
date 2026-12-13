// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The key backup (docs/adr/0006, "Recovery"): a random backup key, wrapped
// once by a key from a passkey's WebAuthn PRF output and once by a key from
// the recovery code, and the backup's entries encrypted with it. Only
// WebCrypto; the server gets wraps and ciphertext only.

const subtle = () => globalThis.crypto.subtle;
const random = (n: number) => globalThis.crypto.getRandomValues(new Uint8Array(n));
const encoder = new TextEncoder();

/** The wrap format's version, the first byte of every wrap and entry. */
const version = 1;

/** Bytes as an ArrayBuffer-backed view, which WebCrypto takes. */
const buf = (b: Uint8Array) => new Uint8Array(b);

async function deriveKey(secret: Uint8Array, salt: Uint8Array, info: string, usage: KeyUsage[]) {
  const ikm = await subtle().importKey('raw', buf(secret), 'HKDF', false, ['deriveKey']);
  return subtle().deriveKey(
    { name: 'HKDF', hash: 'SHA-256', salt: buf(salt), info: encoder.encode(info) },
    ikm,
    { name: 'AES-GCM', length: 256 },
    false,
    usage,
  );
}

async function seal(key: CryptoKey, plain: Uint8Array, prefix: Uint8Array): Promise<Uint8Array> {
  const iv = random(12);
  const ct = new Uint8Array(
    await subtle().encrypt({ name: 'AES-GCM', iv, additionalData: buf(prefix) }, key, buf(plain)),
  );
  return concat(prefix, iv, ct);
}

async function open(key: CryptoKey, sealed: Uint8Array, prefixLength: number): Promise<Uint8Array> {
  const prefix = sealed.slice(0, prefixLength);
  const iv = sealed.slice(prefixLength, prefixLength + 12);
  const ct = sealed.slice(prefixLength + 12);
  return new Uint8Array(
    await subtle().decrypt({ name: 'AES-GCM', iv, additionalData: prefix }, key, ct),
  );
}

export function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

/** A new backup key: 32 random bytes. */
export const newBackupKey = () => random(32);

// Crockford's base32: no I, L, O or U, so a code read aloud or typed again
// is not misread.
const alphabet = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';

/** A new recovery code: 160 random bits as 32 characters in groups of four. */
export function newRecoveryCode(): string {
  const bytes = random(20);
  let bits = 0;
  let value = 0;
  let out = '';
  for (const b of bytes) {
    value = ((value << 8) | b) & 0xffff;
    bits += 8;
    while (bits >= 5) {
      out += alphabet.charAt((value >>> (bits - 5)) & 31);
      bits -= 5;
    }
  }
  return out.match(/.{4}/g)?.join('-') ?? out;
}

/** The recovery code's 20 bytes; undefined for a code that is none. A
 * typed code may have lower case, spaces or dashes, and I, L and O for 1,
 * 1 and 0. */
export function recoveryBytes(code: string): Uint8Array | undefined {
  const clean = code.toUpperCase().replace(/[\s-]/g, '').replace(/[IL]/g, '1').replace(/O/g, '0');
  if (clean.length !== 32) return undefined;
  const out = new Uint8Array(20);
  let bits = 0;
  let value = 0;
  let at = 0;
  for (const c of clean) {
    const v = alphabet.indexOf(c);
    if (v < 0) return undefined;
    value = ((value << 5) | v) & 0xffff;
    bits += 5;
    if (bits >= 8) {
      out[at++] = (value >>> (bits - 8)) & 255;
      bits -= 8;
    }
  }
  return out;
}

/** The backup key wrapped by the recovery code: version, salt, nonce and
 * ciphertext. */
export async function wrapWithCode(backupKey: Uint8Array, code: string): Promise<Uint8Array> {
  const secret = recoveryBytes(code);
  if (!secret) throw new Error('not a recovery code');
  const salt = random(16);
  const key = await deriveKey(secret, salt, 'aiyori recovery code v1', ['encrypt']);
  return seal(key, backupKey, concat(Uint8Array.of(version), salt));
}

/** The backup key from its wrap by the recovery code; it throws for a
 * wrong code. */
export async function unwrapWithCode(wrapped: Uint8Array, code: string): Promise<Uint8Array> {
  const secret = recoveryBytes(code);
  if (!secret) throw new Error('not a recovery code');
  const key = await deriveKey(secret, wrapped.slice(1, 17), 'aiyori recovery code v1', ['decrypt']);
  return open(key, wrapped, 17);
}

/** A new PRF input for a passkey's wrap: 32 random bytes. */
export const newPrfSalt = () => random(32);

/** The PRF input a passkey's wrap was made with, which the browser asks
 * the passkey to evaluate. */
export const prfSaltOf = (wrapped: Uint8Array) => wrapped.slice(1, 33);

/** The backup key wrapped by a passkey's PRF output for prfSalt. */
export async function wrapWithPrf(
  backupKey: Uint8Array,
  prfSalt: Uint8Array,
  prfOutput: Uint8Array,
): Promise<Uint8Array> {
  const salt = random(16);
  const key = await deriveKey(prfOutput, salt, 'aiyori passkey prf v1', ['encrypt']);
  return seal(key, backupKey, concat(Uint8Array.of(version), prfSalt, salt));
}

/** The backup key from its wrap by a passkey's PRF output. */
export async function unwrapWithPrf(
  wrapped: Uint8Array,
  prfOutput: Uint8Array,
): Promise<Uint8Array> {
  const key = await deriveKey(prfOutput, wrapped.slice(33, 49), 'aiyori passkey prf v1', [
    'decrypt',
  ]);
  return open(key, wrapped, 49);
}

async function entryKey(backupKey: Uint8Array, usage: KeyUsage[]) {
  return deriveKey(backupKey, new Uint8Array(16), 'aiyori backup entries v1', usage);
}

/** An entry of the backup: value as JSON, encrypted with the backup key. */
export async function sealEntry(backupKey: Uint8Array, value: unknown): Promise<Uint8Array> {
  return seal(
    await entryKey(backupKey, ['encrypt']),
    encoder.encode(JSON.stringify(value)),
    Uint8Array.of(version),
  );
}

/** An entry's value; it throws for an entry of another backup key. */
export async function openEntry(backupKey: Uint8Array, sealed: Uint8Array): Promise<unknown> {
  const plain = await open(await entryKey(backupKey, ['decrypt']), sealed, 1);
  try {
    return JSON.parse(new TextDecoder().decode(plain)) as unknown;
  } catch {
    // The parser's message quotes the decrypted text.
    throw new Error('a backup entry is not JSON');
  }
}

/** An entry's dedupe key: HMAC-SHA-256 under a key from the backup key of
 * what the entry is (say, a message's channel and id), so every device
 * names the same entry alike and the server keeps it once, learning
 * nothing of it. */
export async function dedupeOf(backupKey: Uint8Array, what: string): Promise<Uint8Array> {
  const ikm = await subtle().importKey('raw', buf(backupKey), 'HKDF', false, ['deriveKey']);
  const key = await subtle().deriveKey(
    {
      name: 'HKDF',
      hash: 'SHA-256',
      salt: new Uint8Array(16),
      info: encoder.encode('aiyori backup dedupe v1'),
    },
    ikm,
    { name: 'HMAC', hash: 'SHA-256', length: 256 },
    false,
    ['sign'],
  );
  return new Uint8Array(await subtle().sign('HMAC', key, encoder.encode(what)));
}

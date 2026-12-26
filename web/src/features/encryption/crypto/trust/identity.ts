// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A person's identity key certifies their devices; members check every
// credential their groups meet against the roster: a known device must
// have the certified key its owner's identity key signed, and that key
// must be the one first seen for the person (docs/adr/0006).
import type { AuthenticationService, CredentialBatchItem } from 'ts-mls';

import { concat } from '../backup';
import { canonicalUuid, fromBase64, sameBytes, toBase64 } from '../bytes';
import { ciphersuite, credentialOwner } from '../mls';
import type { Roster } from '../server';

const encoder = new TextEncoder();
const label = encoder.encode('aiyori device certificate v1\u0000');
const revocationLabel = encoder.encode('aiyori device revocation v1\u0000');

/** A UUID's 16 bytes; it throws for any other spelling than the API's, so
 * no two spellings of one id sign or name differently. */
function uuidBytes(id: string): Uint8Array {
  if (!canonicalUuid.test(id)) throw new Error('not a UUID');
  const hex = id.replace(/-/g, '');
  return Uint8Array.from({ length: 16 }, (_, i) => parseInt(hex.slice(i * 2, i * 2 + 2), 16));
}

/** What the identity key signs for a device (devices.CertificateMessage). */
export const certificateMessage = (userId: string, signatureKey: Uint8Array) =>
  concat(label, uuidBytes(userId), signatureKey);

/** What the identity key signs to revoke a device
 * (devices.RevocationMessage). */
export const revocationMessage = (userId: string, signatureKey: Uint8Array) =>
  concat(revocationLabel, uuidBytes(userId), signatureKey);

/** The identity key's revocation of a device's signature key. */
export async function revoke(
  identitySignKey: Uint8Array,
  userId: string,
  signatureKey: Uint8Array,
) {
  return (await ciphersuite()).signature.sign(
    identitySignKey,
    revocationMessage(userId, signatureKey),
  );
}

/** Whether a revocation is the identity key's signature of the device. */
export async function revoked(
  identityKey: Uint8Array,
  userId: string,
  signatureKey: Uint8Array,
  revocation: Uint8Array,
) {
  return (await ciphersuite()).signature.verify(
    identityKey,
    revocationMessage(userId, signatureKey),
    revocation,
  );
}

/** A new identity key pair (Ed25519). */
export const newIdentity = async () => (await ciphersuite()).signature.keygen();

/** The identity key's certificate for a device's signature key. */
export async function certify(
  identitySignKey: Uint8Array,
  userId: string,
  signatureKey: Uint8Array,
) {
  return (await ciphersuite()).signature.sign(
    identitySignKey,
    certificateMessage(userId, signatureKey),
  );
}

/** Whether the roster's device is certified by its member's identity key. */
export async function certified(
  identityKey: Uint8Array | undefined,
  userId: string,
  signatureKey: Uint8Array,
  certificate: Uint8Array,
) {
  if (!identityKey) return false;
  return (await ciphersuite()).signature.verify(
    identityKey,
    certificateMessage(userId, signatureKey),
    certificate,
  );
}

/** Identity keys seen first, per person; a changed one is a warning. */
export type Pins = Map<string, string>;

/** Pins the roster's identity keys seen the first time; it returns the
 * people pinned now. */
export function pin(pins: Pins, roster: Roster): string[] {
  const added: string[] = [];
  for (const m of roster.members) {
    if (!m.identityKey || pins.has(m.userId)) continue;
    pins.set(m.userId, toBase64(m.identityKey));
    added.push(m.userId);
  }
  return added;
}

/** A device this client verified: its owner and certified signature key. */
export interface Certified {
  userId: string;
  signatureKey: string;
}

/** Devices by id that this client ever verified, now or before. */
export type Known = Map<string, Certified>;

/** The roster's devices certified by their owner's pinned identity key:
 * a server that swaps a person's identity key gets none of that person's
 * devices trusted until the reader accepts the new key (acceptIdentity). */
export async function trustedDevices(roster: Roster, pins: Pins): Promise<Known> {
  const out: Known = new Map();
  for (const m of roster.members) {
    const pinned = pins.get(m.userId);
    if (pinned === undefined) continue;
    for (const d of m.devices) {
      if (d.userId !== m.userId) continue;
      if (await certified(fromBase64(pinned), m.userId, d.signatureKey, d.certificate))
        out.set(d.id, { userId: m.userId, signatureKey: toBase64(d.signatureKey) });
    }
  }
  return out;
}

function itemProblem(known: Known, item: CredentialBatchItem): string | undefined {
  const who = credentialOwner(item.credential);
  if (!who) return 'a credential that names no device';
  const k = known.get(who.deviceId);
  // Fail closed: a device is accepted only when this client verified its
  // owner's certificate for exactly this key, now or before (a device
  // since removed, met in a past commit). The server's roster alone never
  // lets a device in.
  if (!k || k.userId !== who.userId) return `device ${who.deviceId} is not certified`;
  if (!sameBytes(fromBase64(k.signatureKey), item.signaturePublicKey))
    return `device ${who.deviceId} with another key`;
  return undefined;
}

/** The authentication service every member applies the same way to a
 * commit: a leaf must name a device, nothing more. Whether this client
 * trusts the device is its own policy, applied after (it commits out
 * every leaf it does not trust before it writes, and calls a message from
 * one unverified), never to decide whether a commit counts: members who
 * trust differently would follow different groups. */
export function memberAuthentication(): AuthenticationService {
  return {
    batchSize: 16,
    validateCredentialBatch(batches) {
      const nameless = batches.flat().some((item) => !credentialOwner(item.credential));
      return Promise.resolve(
        nameless ? { kind: 'error', error: 'a credential that names no device' } : { kind: 'ok' },
      );
    },
  };
}

/** The authentication service on the devices this client verified. */
export function knownAuthentication(known: Known): AuthenticationService {
  return {
    batchSize: 16,
    validateCredentialBatch(batches) {
      for (const item of batches.flat()) {
        const problem = itemProblem(known, item);
        if (problem) return Promise.resolve({ kind: 'error', error: problem });
      }
      return Promise.resolve({ kind: 'ok' });
    },
  };
}

/** A key's fingerprint for people to compare out of band, as in Signal's
 * safety numbers: SHA-256 of the key as twelve groups of five digits. */
export async function fingerprint(key: Uint8Array): Promise<string> {
  const d = new Uint8Array(await crypto.subtle.digest('SHA-256', new Uint8Array(key)));
  const groups: string[] = [];
  for (let i = 0; i < 12; i++) {
    const n = ((d[i * 2] ?? 0) << 16) | ((d[i * 2 + 1] ?? 0) << 8) | (d[24 + (i % 8)] ?? 0);
    groups.push(String(n % 100000).padStart(5, '0'));
  }
  return groups.join(' ');
}

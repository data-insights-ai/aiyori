// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What MLS bytes and credentials say before any group state reads them
// (docs/adr/0006): who a credential names, a message's cleartext epoch and
// content type, and whom a KeyPackage, welcome or GroupInfo is for. The
// server's word is checked against these, never taken for them.
import {
  type Credential,
  type MlsMessage,
  contentTypes,
  decode,
  defaultCredentialTypes,
  encode,
  type GroupContext,
  mlsMessageDecoder,
  mlsMessageEncoder,
  wireformats,
} from 'ts-mls';

import { canonicalUuid } from '../bytes';

const encoder = new TextEncoder();

/** The credential of a device: `<userId>:<deviceId>`. */
export const credentialOf = (userId: string, deviceId: string): Credential => ({
  credentialType: defaultCredentialTypes.basic,
  identity: encoder.encode(`${userId}:${deviceId}`),
});

/** Who a credential names; undefined for one that names no device, or
 * names it in another spelling than the API's. */
export function credentialOwner(c: Credential): { userId: string; deviceId: string } | undefined {
  if (c.credentialType !== defaultCredentialTypes.basic || !('identity' in c)) return undefined;
  const [userId, deviceId, rest] = new TextDecoder().decode(c.identity).split(':');
  return userId &&
    deviceId &&
    rest === undefined &&
    [userId, deviceId].every((id) => canonicalUuid.test(id))
    ? { userId, deviceId }
    : undefined;
}

export const wrap = (m: MlsMessage) => encode(mlsMessageEncoder, m);

/** Bytes as an MLS message; undefined for bytes that are none, which the
 * decoder throws for when they end early. */
function read(bytes: Uint8Array): MlsMessage | undefined {
  try {
    return decode(mlsMessageDecoder, bytes);
  } catch {
    return undefined;
  }
}

export function unwrap(bytes: Uint8Array): MlsMessage {
  const m = read(bytes);
  if (!m) throw new Error('not an MLS message');
  return m;
}

export const hex = (b: Uint8Array) =>
  Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');

/** The refs of the KeyPackages a welcome is for. */
export function welcomeRefs(welcome: Uint8Array): string[] {
  const m = unwrap(welcome);
  if (m.wireformat !== wireformats.mls_welcome) throw new Error('not a welcome');
  return m.welcome.secrets.map((s) => hex(s.newMember));
}

/** A group message's cleartext framing: its epoch and content type. */
function framing(bytes: Uint8Array) {
  const m = read(bytes);
  if (m?.wireformat === wireformats.mls_private_message)
    return { epoch: m.privateMessage.epoch, type: m.privateMessage.contentType };
  if (m?.wireformat === wireformats.mls_public_message)
    return { epoch: m.publicMessage.content.epoch, type: m.publicMessage.content.contentType };
  return undefined;
}

/** The epoch of a commit; undefined for bytes that are none (an
 * application message, a proposal, anything else). */
export function commitEpoch(bytes: Uint8Array): bigint | undefined {
  const f = framing(bytes);
  return f?.type === contentTypes.commit ? f.epoch : undefined;
}

/** The epoch a group message was sent in; undefined for another message. */
export const epochOf = (bytes: Uint8Array) => framing(bytes)?.epoch;

const decoder = new TextDecoder();

/** A channel's group id in a generation: the channel's id, then "#" and
 * the generation for every group after the first (a member's reset). */
export const groupIdOf = (channelId: string, generation: number) =>
  generation === 0 ? channelId : `${channelId}#${String(generation)}`;

/** The channel and generation a group id names; generation -1 for an id
 * that names none. */
export function groupOfId(id: Uint8Array): { channelId: string; generation: number } {
  const [channelId = '', generation, rest] = decoder.decode(id).split('#');
  if (rest !== undefined) return { channelId: '', generation: -1 };
  if (generation === undefined) return { channelId, generation: 0 };
  return { channelId, generation: /^[1-9]\d{0,8}$/.test(generation) ? Number(generation) : -1 };
}

/** The group a GroupInfo is of; undefined for bytes that are no GroupInfo. */
export function groupInfoGroup(bytes: Uint8Array) {
  const m = read(bytes);
  return m?.wireformat === wireformats.mls_group_info
    ? groupOfId(m.groupInfo.groupContext.groupId)
    : undefined;
}

/** The channel a GroupInfo's group belongs to; undefined for bytes that
 * are no GroupInfo. */
export const groupInfoChannel = (bytes: Uint8Array) => groupInfoGroup(bytes)?.channelId;

/** The group context a GroupInfo states; undefined for bytes that are no
 * GroupInfo. */
export function groupInfoContext(bytes: Uint8Array): GroupContext | undefined {
  const m = read(bytes);
  return m?.wireformat === wireformats.mls_group_info ? m.groupInfo.groupContext : undefined;
}

/** The group an application message was sent in; undefined for other
 * bytes. */
export function messageGroup(bytes: Uint8Array) {
  const m = read(bytes);
  if (m?.wireformat === wireformats.mls_private_message) return groupOfId(m.privateMessage.groupId);
  if (m?.wireformat === wireformats.mls_public_message)
    return groupOfId(m.publicMessage.content.groupId);
  return undefined;
}

/** Who a KeyPackage names and its signature key; undefined for bytes that
 * are none or name no device. */
export function keyPackageOwner(bytes: Uint8Array) {
  const m = read(bytes);
  if (m?.wireformat !== wireformats.mls_key_package) return undefined;
  const who = credentialOwner(m.keyPackage.leafNode.credential);
  return who && { ...who, signatureKey: m.keyPackage.leafNode.signaturePublicKey };
}

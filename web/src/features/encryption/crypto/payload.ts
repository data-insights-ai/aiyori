// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What an encrypted message carries inside its MLS ciphertext: where it
// belongs (its id, channel and thread, so a reader notices a message the
// server lists elsewhere), its place among its sender's messages, the text
// and, for each attached file, the key that opens it with its real name
// and type, as the server keeps the file only as encrypted bytes under a
// fixed name (ADR 0006).

/** An attached file's key and what the server must not see of it. */
export interface SealedFile {
  attachmentId: string;
  /** The AES-GCM key, 32 bytes in base64. */
  key: string;
  name: string;
  type: string;
  size: number;
}

/** What a sealed poll's message seals beside its question, the text
 * (docs/explanation/documents-and-polls.md, "Polls, sealed"): the options, whose values are their
 * positions from "1" as a plain poll's, and whether a vote chooses
 * several. */
export interface SealedPollContent {
  options: string[];
  multiple: boolean;
  anonymous?: AnonymousPollContent;
}

/** What makes a sealed poll's ballots anonymous, sealed so that every
 * member votes by the same: the public key that signs its tokens
 * (SubjectPublicKeyInfo, base64), whether a vote may change, and when it
 * closes. */
export interface AnonymousPollContent {
  publicKey: string;
  votes: 'changeable' | 'final';
  closesAt: string;
}

/** Where in a sealed document's text a comment stands: the words from and
 * to these positions of a version. */
export interface SealedCommentPlace {
  documentId: string;
  version: number;
  range: [from: number, to: number];
}

/** What a person writes: the text and the files, a poll's options, the
 * document the message stands for, or the words of one it is about. */
export interface Content {
  text: string;
  files: SealedFile[];
  poll?: SealedPollContent;
  document?: { id: string };
  comment?: SealedCommentPlace;
}

/** Where a message belongs, as its sender sealed it. */
export interface Place {
  id: string;
  channelId: string;
  /** The thread's first message; null for a message in the channel. */
  threadRootId: string | null;
  /** The sending device's count of its messages in the channel, so its
   * messages keep their order whatever the server lists. */
  seq: number;
}

/** A message's plaintext. kind sets it apart from a ballot's, which is
 * sealed in the same group (ballots.ts); messages sealed before it was
 * named lack it. */
export interface Payload extends Content, Place {
  v: 2;
  kind?: 'message';
}

import { fromBase64 as unb64, toBase64 as b64 } from './bytes';

const random = (n: number) => globalThis.crypto.getRandomValues(new Uint8Array(n));

export const encodePayload = (p: Payload) => new TextEncoder().encode(JSON.stringify(p));

const isPlace = (p: Partial<Payload>) =>
  typeof p.id === 'string' &&
  typeof p.channelId === 'string' &&
  (p.threadRootId === null || typeof p.threadRootId === 'string') &&
  Number.isSafeInteger(p.seq);

/** The most options a poll takes (the API's). */
const mostOptions = 20;

const isAnonymous = (a: unknown) => {
  const { publicKey, votes, closesAt } = (a ?? {}) as Partial<AnonymousPollContent>;
  return (
    typeof publicKey === 'string' &&
    (votes === 'changeable' || votes === 'final') &&
    typeof closesAt === 'string' &&
    !Number.isNaN(Date.parse(closesAt))
  );
};

/** One that says it is anonymous and does not say how is no poll: its
 * ballots must not go under their voters' names instead. */
const isPoll = (p: unknown): p is SealedPollContent => {
  const o = (p ?? {}) as Partial<SealedPollContent>;
  return (
    typeof o.multiple === 'boolean' &&
    Array.isArray(o.options) &&
    o.options.length >= 2 &&
    o.options.length <= mostOptions &&
    o.options.every((x) => typeof x === 'string') &&
    (o.anonymous === undefined || isAnonymous(o.anonymous))
  );
};

const isDocument = (d: unknown): d is { id: string } =>
  typeof (d as { id?: unknown } | null)?.id === 'string';

const isComment = (c: unknown): c is SealedCommentPlace => {
  const { documentId, version, range } = (c ?? {}) as Partial<SealedCommentPlace>;
  return (
    typeof documentId === 'string' &&
    Number.isSafeInteger(version) &&
    Array.isArray(range) &&
    (range as unknown[]).length === 2 &&
    range.every((n) => Number.isSafeInteger(n) && n >= 0) &&
    range[0] < range[1]
  );
};

/** The payload of decrypted bytes; undefined for bytes that are none. A
 * poll, document or comment that is none is left out: the message shows
 * its text. */
export function decodePayload(bytes: Uint8Array): Payload | undefined {
  try {
    const p = JSON.parse(new TextDecoder().decode(bytes)) as Partial<Payload>;
    const { kind } = p as { kind?: unknown };
    if (kind !== undefined && kind !== 'message') return undefined;
    if (p.v !== 2 || typeof p.text !== 'string' || !Array.isArray(p.files) || !isPlace(p))
      return undefined;
    if (p.poll !== undefined && !isPoll(p.poll)) delete p.poll;
    if (p.document !== undefined && !isDocument(p.document)) delete p.document;
    if (p.comment !== undefined && !isComment(p.comment)) delete p.comment;
    return p as Payload;
  } catch {
    return undefined;
  }
}

/** A file encrypted with a new key: the nonce, then the ciphertext. */
export async function sealFile(plain: Uint8Array): Promise<{ bytes: Uint8Array; key: string }> {
  const raw = random(32);
  const key = await crypto.subtle.importKey('raw', raw, 'AES-GCM', false, ['encrypt']);
  const iv = random(12);
  const ct = new Uint8Array(
    await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, new Uint8Array(plain)),
  );
  const bytes = new Uint8Array(12 + ct.length);
  bytes.set(iv);
  bytes.set(ct, 12);
  return { bytes, key: b64(raw) };
}

/** A file's bytes from what sealFile made; it throws for a wrong key. */
export async function openFile(bytes: Uint8Array, key: string): Promise<Uint8Array> {
  const k = await crypto.subtle.importKey('raw', unb64(key), 'AES-GCM', false, ['decrypt']);
  return new Uint8Array(
    await crypto.subtle.decrypt({ name: 'AES-GCM', iv: bytes.slice(0, 12) }, k, bytes.slice(12)),
  );
}

/** Who sent a message, from the leaf that encrypted it. verified is
 * false when that device was not trusted in the message's epoch (revoked
 * since, its owner's key changed), or the message says it belongs
 * elsewhere or out of its sender's order: the page shows it unverified. */
export interface Sender {
  userId: string;
  deviceId: string;
  verified: boolean;
}

/** A message as the device sees it. misplaced: its sealed id, channel or
 * thread is not where the server lists it. */
export type Opened =
  | { state: 'open'; payload: Payload; sender: Sender; misplaced?: true }
  | { state: 'beforeJoined' }
  | { state: 'notYet' };

/** A message the device keeps, and hands to the key backup. */
export interface Kept {
  channelId: string;
  messageId: string;
  payload: Payload;
  sender: Sender;
}

/** A message the server lists, as the device reads it. */
export interface Listed {
  id: string;
  threadRootId?: string | undefined;
  ciphertext: Uint8Array;
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An entry of a sealed document as the server keeps it
// (docs/explanation/documents-and-polls.md, "Documents, sealed"): in clear
// where it belongs and what it follows, sealed what it says. All of the
// clear part is authenticated with the ciphertext and signed, so the server
// cannot show an entry in another place, and the hash of the whole is what
// the next entry names.
import type { Place } from '../groups';
import type { Seal } from '../underSecret';

/** What an entry is: edits, the whole text, another member's text against
 * a snapshot, or the choice between those. */
export type EntryKind = 'commit' | 'snapshot' | 'objection' | 'settling';

const kinds: readonly unknown[] = ['commit', 'snapshot', 'objection', 'settling'];

/** What an entry says in clear, as its writer hands it in. */
export interface EntryHead {
  kind: EntryKind;
  documentId: string;
  /** The version it was made on; an objection's, the last its writer
   * accepted. */
  version: number;
  ref: string;
  /** The number of the schema it is written in. */
  schema: number;
  /** The hash of the entry right before, "" for the first. */
  previous: string;
  /** Further entries it follows, of halves that split. */
  others: readonly string[];
  /** The hash of the text a settling chooses, or of the snapshot an
   * objection is against. */
  names?: string | undefined;
}

/** An entry's envelope, short names as it is sent often. */
export interface EntryEnvelope extends Place, Seal {
  v: 1;
  k: EntryKind;
  l: number;
  d: string;
  b: number;
  r: string;
  m: number;
  p: string;
  o: string[];
  t?: string;
}

/** The most further entries one names. */
export const maxOthers = 64;

export type EntryPlace = Omit<EntryEnvelope, keyof Seal>;

export const placed = (head: EntryHead, at: Place & { l: number }): EntryPlace => ({
  v: 1,
  k: head.kind,
  g: at.g,
  e: at.e,
  l: at.l,
  d: head.documentId,
  b: head.version,
  r: head.ref,
  m: head.schema,
  p: head.previous,
  o: [...head.others],
  ...(head.names === undefined ? {} : { t: head.names }),
});

/** What an entry is bound to, in one order whatever the envelope's. */
export const boundTo = (channelId: string, e: EntryPlace) =>
  `aiyori document\n${JSON.stringify([channelId, e.k, e.g, e.e, e.l, e.d, e.b, e.r, e.m, e.p, e.o, e.t ?? null])}`;

const count = (x: unknown) => Number.isSafeInteger(x) && (x as number) >= 0;
const text = (x: unknown) => typeof x === 'string';

/** The envelope of a stored entry; undefined for what is none. */
export function entryOf(sealed: string): EntryEnvelope | undefined {
  try {
    const e = JSON.parse(sealed) as Partial<EntryEnvelope>;
    const ok =
      e.v === 1 &&
      kinds.includes(e.k) &&
      [e.g, e.e, e.l, e.b, e.m].every(count) &&
      [e.d, e.r, e.p, e.n, e.c, e.s].every(text) &&
      Array.isArray(e.o) &&
      e.o.length <= maxOthers &&
      e.o.every(text) &&
      (e.t === undefined || text(e.t));
    return ok ? (e as EntryEnvelope) : undefined;
  } catch {
    return undefined;
  }
}

export const headOf = (e: EntryEnvelope): EntryHead => ({
  kind: e.k,
  documentId: e.d,
  version: e.b,
  ref: e.r,
  schema: e.m,
  previous: e.p,
  others: e.o,
  names: e.t,
});

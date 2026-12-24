// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The server as a sealed document needs it: it orders what it cannot read.
import type { EntryKind } from '../../encryption';

/** An entry, or an objection, as the server keeps it. */
export interface StoredEntry {
  /** The version it made; an objection's, the snapshot's it is against. */
  version: number;
  kind: EntryKind;
  ref: string;
  by?: string | undefined;
  at: string;
  sealed: string;
}

/** What the server says of a document it cannot read. */
export interface About {
  version: number;
  /** The newest snapshot. */
  snapshot: number;
  /** Members objected to that snapshot, and nobody chose yet. */
  contested: boolean;
  /** Half the retention period passed since that snapshot. */
  due: boolean;
}

export interface NewEntry {
  kind: EntryKind;
  /** The version it is made on; an objection's, the snapshot's. */
  version: number;
  ref: string;
  /** The number of the schema it is written in. */
  schema: number;
  sealed: string;
  epoch: number;
}

export interface SealedServer {
  about: () => Promise<About>;
  /** The entries after a version, oldest first, a page of them. */
  entries: (after: number) => Promise<StoredEntry[]>;
  /** The objections to the snapshot of a version. */
  objections: (version: number) => Promise<StoredEntry[]>;
  /** Stores an entry as the next version, or an objection. */
  send: (entry: NewEntry) => Promise<StoredEntry>;
}

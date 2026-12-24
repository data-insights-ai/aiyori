// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The texts a sealed document's members disagree on: a snapshot and the
// objections to it, one per member, each with who sealed it. A person
// chooses one of them, and everyone's device takes that one ("Settling").
import type { EngineOps, OpenedEntry } from '../../encryption';
import { type Entry, sealer } from './chain';
import type { SealedServer, StoredEntry } from './server';
import { type Text, readText } from './text';

/** A text to choose. */
export interface Option {
  /** What a settling names it by. */
  hash: string;
  by?: string | undefined;
  at: string;
  /** None where it is no text, or its sealer is not trusted: it is shown,
   * and cannot be chosen. */
  text?: Text | undefined;
  /** The ends of the halves it stands for. */
  follows: string[];
}

export interface Contest {
  /** The snapshot's version. */
  version: number;
  /** The snapshot first, then the objections. */
  options: Option[];
}

export type Opener = Pick<EngineOps, 'openEntries'>;

/** Opens stored entries, in their order. */
export async function opened(
  engine: Opener,
  channelId: string,
  stored: readonly StoredEntry[],
): Promise<Entry[]> {
  if (stored.length === 0) return [];
  const made = await engine.openEntries(
    channelId,
    stored.map((s) => s.sealed),
  );
  return stored.map((s, i) => ({ ...s, opened: made[i] as OpenedEntry }));
}

/** A text as listed, held to who sealed it and what for. */
function option(e: Entry, documentId: string, snapshot?: string): Option {
  const { opened: o } = e;
  const follows = 'head' in o ? [o.head.previous, ...o.head.others] : [];
  const option: Option = { hash: o.hash, by: e.by ?? sealer(o), at: e.at, follows };
  if (o.state !== 'open') return option;
  const { head, sender } = o;
  const right =
    head.documentId === documentId &&
    sender.verified &&
    (e.by === undefined || e.by === sender.userId) &&
    (snapshot === undefined
      ? head.kind === 'snapshot'
      : head.kind === 'objection' && head.names === snapshot);
  const read = right ? readText(o.plain) : undefined;
  return read ? { ...option, text: { title: read.title, doc: read.doc } } : option;
}

/** A snapshot with the objections the server lists to it. */
export async function contestOf(
  p: { engine: Opener; server: SealedServer; channelId: string; documentId: string },
  version: number,
): Promise<Contest | undefined> {
  const [stored] = await p.server.entries(version - 1);
  if (stored?.version !== version || stored.kind !== 'snapshot') return undefined;
  const against = await p.server.objections(version);
  const [snapshot, ...objections] = await opened(p.engine, p.channelId, [stored, ...against]);
  if (!snapshot) return undefined;
  const { hash } = snapshot.opened;
  return {
    version,
    options: [
      option(snapshot, p.documentId),
      ...objections.map((o) => option(o, p.documentId, hash)),
    ],
  };
}

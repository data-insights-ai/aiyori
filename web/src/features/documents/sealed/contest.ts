// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The texts a sealed document's members disagree on: a snapshot and the
// objections to it, one per member, each with who sealed it. A person
// chooses one of them, and everyone's device takes that one ("Settling").
import type { EngineOps, OpenedEntry } from '../../encryption';
import { schemaNumber } from '../schemaNumber';
import { type Entry, sealer, unvouched } from './chain';
import type { SealedServer, StoredEntry } from './server';
import { type Text, readEdit, readText } from './text';

/** A text to choose. */
export interface Option {
  /** What a settling names it by. */
  hash: string;
  by?: string | undefined;
  at: string;
  /** None where it is no text, or its sealer is not trusted: it is shown,
   * and cannot be chosen. */
  text?: Text | undefined;
  /** The ends of the halves it stands for, the one its writer held first;
   * none where there is no text to choose. */
  follows: string[];
}

export interface Contest {
  /** The snapshot's version. */
  version: number;
  /** The snapshot first, then the objections. */
  options: Option[];
}

type Opened = Extract<OpenedEntry, { state: 'open' }>;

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

/** Whether a text is listed by who sealed it, for what and where: the server
 * may list an older one in its place. An objection names the snapshot by its
 * hash, as its writer may not hold the version before it. */
function inPlace(
  e: Entry,
  { head, sender }: Opened,
  documentId: string,
  snapshot: string | undefined,
) {
  const sealed =
    head.documentId === documentId &&
    head.kind === e.kind &&
    head.ref === e.ref &&
    head.schema <= schemaNumber;
  const right =
    snapshot === undefined
      ? head.kind === 'snapshot' && head.version === e.version - 1
      : head.kind === 'objection' && head.names === snapshot;
  const from = sender.verified && (e.by === undefined || e.by === sender.userId);
  return sealed && right && from;
}

/** A text as listed; without it where it cannot be read or is not in its
 * place. */
function option(e: Entry, documentId: string, snapshot?: string): Option {
  const { opened: o } = e;
  const option: Option = { hash: o.hash, by: e.by ?? sealer(o), at: e.at, follows: [] };
  if (o.state !== 'open') return option;
  const read = inPlace(e, o, documentId, snapshot) ? readText(o.plain) : undefined;
  if (!read) return option;
  const follows = [o.head.previous, ...o.head.others];
  return { ...option, text: { title: read.title, doc: read.doc }, follows };
}

/** The ends of all halves whose texts are to choose. An entry names only so
 * many: what each writer held comes before what they say of others, or one
 * who names many that are none would push a half out. */
export const ends = ({ options }: Contest): string[] => [
  ...options.flatMap((o) => o.follows.slice(0, 1)),
  ...options.flatMap((o) => o.follows.slice(1)),
];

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

/** Who changed the document in these entries, and how often. */
export function editorsOf(entries: readonly Entry[], documentId: string) {
  const out = new Map<string | undefined, number>();
  for (const e of entries) {
    if (e.kind !== 'commit' || unvouched(e, documentId)) continue;
    const edit = e.opened.state === 'open' ? readEdit(e.opened.plain) : undefined;
    // One this device cannot open may have changed something.
    if (e.opened.state !== 'closed' && !edit?.steps.length && !edit?.title) continue;
    out.set(e.by, (out.get(e.by) ?? 0) + 1);
  }
  return out;
}

/** The newest snapshot among entries, unless a settling came after it: its
 * objections stand open, or may still come. One nobody vouches for ends
 * that too, as the server takes no more objections; it changes no text. */
export function openSnapshot(entries: readonly Entry[]): Entry | undefined {
  const last = entries.findLast((e) => e.kind === 'snapshot' || e.kind === 'settling');
  return last?.kind === 'snapshot' ? last : undefined;
}

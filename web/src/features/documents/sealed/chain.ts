// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// How a device follows a sealed document's entries, in the order the server
// lists them (docs/explanation/documents-and-polls.md, "Documents,
// sealed"). It takes an entry only when who sealed it, where it belongs and
// what it follows all hold, and when the text it was made on is this
// device's. Otherwise it stops and says why: it never guesses. A stopped
// device goes on from a snapshot or a settling that names what it accepted
// last, by a hash of the entry or through the entries between.
import type { Step } from '@tiptap/pm/transform';

import type { EntryHead, OpenedEntry, Place } from '../../encryption';
import { documentSchema, emptyDocument } from '../schema';
import { schemaNumber } from '../schemaNumber';
import { replacing } from '../steps';
import { applied } from './rules';
import { type Ranges, type Text, hashOf, readEdit, readText } from './text';

/** An entry as the server lists it. `by` is none once its account is
 * erased. */
export interface Entry {
  version: number;
  kind: EntryHead['kind'];
  ref: string;
  by?: string | undefined;
  at: string;
  opened: OpenedEntry;
}

/** The snapshot a device took last. */
export interface SnapshotTaken {
  version: number;
  hash: string;
  place: Place;
  /** What it followed: the ends of the halves it brings together. */
  follows: string[];
  /** A settling chose a text since: its objections are done with. */
  settled: boolean;
}

/** A document as far as a device accepted it. */
export interface Held {
  version: number;
  /** The hash of the entry that made the version. */
  hash: string;
  place: Place;
  text: Text;
  /** The hash of the text. */
  base: string;
  snapshot: SnapshotTaken;
}

/** Why a device stopped. forged: no entry of a member, or not one for this
 * place. split: it does not follow what this device accepted. text: made on
 * another text. snapshot: a snapshot whose text is not this device's.
 * order: sealed in an earlier epoch than what it follows. sender: by a
 * device not trusted. unknown: a settling names a text the server does not
 * list. closed: this device was away longer than an epoch's secret stays,
 * and waits for a snapshot it can open. gap: entries since are deleted.
 * back: the server's list ends before what this device accepted.
 * outdated: this page is older than the entry. */
export type Why =
  | 'forged'
  | 'split'
  | 'text'
  | 'snapshot'
  | 'order'
  | 'sender'
  | 'unknown'
  | 'closed'
  | 'gap'
  | 'back'
  | 'outdated';

export interface Stop {
  why: Why;
  version: number;
  /** Whom the entry's own signature names, where it has one. */
  by?: string | undefined;
}

/** What an entry changed on screen: no steps where it was dropped, or left
 * the text as it was. */
export interface Change {
  version: number;
  ref: string;
  kind: Entry['kind'];
  at: string;
  steps: readonly Step[];
  by?: string | undefined;
  /** It broke a rule and is left out, by every device alike. */
  dropped?: boolean;
}

/** The text a settling names by its hash, among the snapshot and its
 * objections; undefined when the server lists none with it that this device
 * can open and trust. */
export type Chosen = (hash: string) => Promise<Text | undefined>;

export interface Followed {
  held: Held;
  /** The hashes of the entries it went through, for a text it can no longer
   * tell from another by its version. */
  line: string[];
  /** The snapshots it took. */
  taken: Entry[];
  changes: Change[];
  stop?: Stop | undefined;
  /** Where it took a snapshot's text on its sealer's word alone, as it
   * could no longer open the edits before: the person is told. */
  trusted?: Stop | undefined;
}

export const empty: Text = { title: '', doc: documentSchema.nodeFromJSON(emptyDocument) };

const older = (a: Place, b: Place) => a.g < b.g || (a.g === b.g && a.e < b.e);

/** Who sealed an entry, where this device could tell. */
export const sealer = (o: OpenedEntry) => ('sender' in o ? o.sender.userId : undefined);

const stop = (why: Why, e: Entry): Stop => ({ why, version: e.version, by: sealer(e.opened) });

/** Why an entry may not be read at all, whatever it follows. */
function refused(e: Entry, documentId: string): Stop | undefined {
  const { opened } = e;
  if (opened.state === 'none') return stop('forged', e);
  const { head } = opened;
  const here =
    head.documentId === documentId &&
    head.version === e.version - 1 &&
    head.ref === e.ref &&
    head.kind === e.kind;
  if (!here) return stop('forged', e);
  if (head.schema > schemaNumber) return stop('outdated', e);
  if (opened.state === 'unknown') return undefined;
  const { sender } = opened;
  return sender.verified && (e.by === undefined || e.by === sender.userId)
    ? undefined
    : stop('sender', e);
}

const linksOf = (o: OpenedEntry): string[] =>
  'head' in o ? [o.head.previous, ...o.head.others] : [];

/** Whether an entry follows the one with this hash. Only a snapshot and a
 * settling bring halves together; a commit follows one entry. */
function follows(o: OpenedEntry, hash: string): boolean {
  if (!('head' in o)) return false;
  const joins = o.head.kind === 'snapshot' || o.head.kind === 'settling';
  return o.head.previous === hash || (joins && o.head.others.includes(hash));
}

/** The step from one text to another, as a commit's. */
export function between(from: Text, to: Text): Step[] {
  const step = replacing(from.doc, to.doc);
  return step ? [step] : [];
}

const snapshotOf = (e: Entry, place: Place): SnapshotTaken => ({
  version: e.version,
  hash: e.opened.hash,
  place,
  follows: linksOf(e.opened),
  settled: false,
});

const halted = (held: Held, s: Stop): Followed => ({
  held,
  line: [],
  taken: [],
  changes: [],
  stop: s,
});

/** An entry on its way into the document this device holds. */
class Taking {
  /** What this device holds once it took the entry, with the same text. */
  readonly #after: Held;

  constructor(
    private readonly held: Held,
    private readonly e: Entry,
    private readonly place: Place,
  ) {
    this.#after = { ...held, version: e.version, hash: e.opened.hash, place };
  }

  stopped(why: Why): Followed {
    return halted(this.held, stop(why, this.e));
  }

  #same(over: Partial<Held> = {}, also: Partial<Change> = {}): Followed {
    const { version, ref, kind, at, opened } = this.e;
    const change: Change = { version, ref, kind, at, steps: [], by: sealer(opened) };
    return {
      held: { ...this.#after, ...over },
      line: [opened.hash],
      taken: [],
      changes: [{ ...change, ...also }],
    };
  }

  async #replaced(text: Text, snapshot: SnapshotTaken): Promise<Followed> {
    const steps = between(this.held.text, text);
    return this.#same({ text, base: await hashOf(text), snapshot }, { steps });
  }

  async settling(chosen: Chosen): Promise<Followed> {
    const { opened } = this.e;
    const text = 'head' in opened ? await chosen(opened.head.names ?? '') : undefined;
    if (!text) return this.stopped('unknown');
    return this.#replaced(text, { ...this.held.snapshot, settled: true });
  }

  async snapshot(lost: boolean): Promise<Followed> {
    const { opened } = this.e;
    const text = opened.state === 'open' ? readText(opened.plain) : undefined;
    if (!text) return this.stopped('snapshot');
    const same = (await hashOf(text)) === this.held.base;
    if (!same && !lost) return this.stopped('snapshot');
    const followed = await this.#replaced(text, snapshotOf(this.e, this.place));
    const trusted = same ? undefined : stop('closed', this.e);
    return { ...followed, taken: [this.e], trusted };
  }

  async commit(): Promise<Followed> {
    const { held } = this;
    const { opened } = this.e;
    const edit = opened.state === 'open' ? readEdit(opened.plain) : undefined;
    if (!edit) return this.#same({}, { dropped: true });
    if (edit.base !== held.base) return this.stopped('text');
    const made = applied(documentSchema, held.text.doc, edit.steps);
    if (!made) return this.#same({}, { dropped: true });
    const text = { title: edit.title ?? held.text.title, doc: made.doc };
    return this.#same({ text, base: await hashOf(text) }, { steps: made.steps });
  }
}

/** What an entry that may be read makes of the document. lost: this device
 * could not read what came between, so a snapshot is not compared with its
 * text, which is older. */
async function take(held: Held, e: Entry, chosen: Chosen, lost = false): Promise<Followed> {
  const { opened } = e;
  if (opened.state === 'none') return halted(held, stop('forged', e));
  const unread = opened.state === 'closed' && e.kind !== 'settling';
  if (unread || opened.state === 'unknown') return halted(held, stop('closed', e));
  const taking = new Taking(held, e, opened.at);
  if (e.kind === 'settling') return taking.settling(chosen);
  if (e.kind === 'snapshot') return taking.snapshot(lost);
  return e.kind === 'commit' ? taking.commit() : taking.stopped('forged');
}

/** Takes the next entry, or stops at it. */
async function next(held: Held, e: Entry, documentId: string, chosen: Chosen): Promise<Followed> {
  const stopped = (s: Stop) => halted(held, s);
  if (e.version > held.version + 1) return stopped(stop('gap', e));
  const no = refused(e, documentId);
  if (no) return stopped(no);
  if (!follows(e.opened, held.hash)) return stopped(stop('split', e));
  if ('at' in e.opened && older(e.opened.at, held.place)) return stopped(stop('order', e));
  return take(held, e, chosen);
}

/**
 * Where a stopped device goes on, at one of the entries from the one it
 * stopped at: a settling, or a snapshot of this device's own text, that
 * follows what it accepted last. An entry says what it follows under its
 * signature, so the way back through the ones between holds even where
 * this device refused those. Where a trusted device sealed one in an epoch
 * whose secret is gone here, a snapshot after it is all this device can
 * know of the text. An entry nobody's signature vouches for leads nowhere:
 * the server could have made it up.
 */
async function resumed(
  held: Held,
  entries: readonly Entry[],
  documentId: string,
  chosen: Chosen,
): Promise<{ index: number; at: string; followed: Followed } | undefined> {
  const signed = (e: Entry) => 'sender' in e.opened;
  /** An edit this device was away for, as far as its signature tells. */
  const missed = (e: Entry) =>
    e.opened.state === 'closed' &&
    e.kind !== 'settling' &&
    !refused(e, documentId) &&
    !older(e.opened.at, held.place);
  /** The entries that follow, and whether this device lost the text on
   * the way there. */
  const reached = new Map([[held.hash, false]]);
  let snapshot: SnapshotTaken | undefined;
  for (const [index, e] of entries.entries()) {
    const ways = [...reached].filter(([hash]) => follows(e.opened, hash)).map(([, lost]) => lost);
    if (ways.length === 0 || !signed(e)) continue;
    const lost = !ways.includes(false);
    reached.set(e.opened.hash, lost || missed(e));
    if (e.kind === 'commit' || refused(e, documentId)) continue;
    if (!('at' in e.opened) || older(e.opened.at, held.place)) continue;
    if (e.kind === 'snapshot') snapshot = snapshotOf(e, e.opened.at);
    const from = e.kind === 'settling' && snapshot ? { ...held, snapshot } : held;
    const followed = await take(from, e, chosen, lost);
    if (followed.stop) continue;
    // A settling joins the halves it names, whichever another window took.
    const joined = e.kind === 'settling' ? linksOf(e.opened) : [];
    const line = [...reached.keys(), ...joined];
    return { index, at: e.at, followed: { ...followed, line } };
  }
  return undefined;
}

/** Follows entries, oldest first, from what this device accepted. */
export async function follow(
  start: Held,
  entries: readonly Entry[],
  documentId: string,
  chosen: Chosen,
): Promise<Followed> {
  let held = start;
  const changes: Change[] = [];
  const line = [start.hash];
  const taken: Entry[] = [];
  let trusted: Stop | undefined;
  const so = (end?: Stop): Followed => ({ held, changes, line, taken, trusted, stop: end });
  const rest: readonly Entry[] = entries.filter((e) => e.version > start.version);
  for (let i = 0; i < rest.length; i++) {
    const e = rest[i] as Entry;
    let followed = await next(held, e, documentId, chosen);
    if (followed.stop) {
      if (followed.stop.why === 'outdated') return so(followed.stop);
      const later = await resumed(held, rest.slice(i), documentId, chosen);
      if (!later) return so(followed.stop);
      // What it refused is passed over, one version each as the editor
      // counts them.
      for (let version = held.version + 1; version < later.followed.held.version; version++) {
        const passed = rest.find((x) => x.version === version);
        const by = passed && sealer(passed.opened);
        changes.push({
          version,
          ref: passed?.ref ?? `passed-${String(version)}`,
          kind: passed?.kind ?? 'commit',
          at: passed?.at ?? later.at,
          steps: [],
          by,
        });
      }
      followed = later.followed;
      i += later.index;
    }
    ({ held } = followed);
    changes.push(...followed.changes);
    line.push(...followed.line);
    taken.push(...followed.taken);
    trusted = followed.trusted ?? trusted;
  }
  return so();
}

/** Starts from a snapshot, as a device does that holds nothing of the
 * document; a stop when its sealer is not trusted or it is no snapshot, and
 * undefined when this device cannot open it: it joined later, and waits for
 * a member's device to seal the next. */
export async function begin(
  e: Entry,
  documentId: string,
): Promise<{ held: Held; ranges: Ranges } | { stop: Stop } | undefined> {
  const no = refused(e, documentId);
  if (no) return { stop: no };
  const { opened } = e;
  if (e.kind !== 'snapshot' || opened.state === 'broken') return { stop: stop('forged', e) };
  if (opened.state !== 'open') return undefined;
  const read = readText(opened.plain);
  if (!read) return { stop: stop('forged', e) };
  const { ranges, ...text } = read;
  return {
    held: {
      version: e.version,
      hash: opened.hash,
      place: opened.at,
      text,
      base: await hashOf(text),
      snapshot: snapshotOf(e, opened.at),
    },
    ranges,
  };
}

/** The newest snapshot among entries, unless a settling came after it: its
 * objections stand open, or may still come. */
export function openSnapshot(entries: readonly Entry[]): Entry | undefined {
  const last = entries.findLast((e) => e.kind === 'snapshot' || e.kind === 'settling');
  return last?.kind === 'snapshot' ? last : undefined;
}

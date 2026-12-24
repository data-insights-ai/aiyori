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
import { documentSchema } from '../schema';
import { schemaNumber } from '../schemaNumber';
import { applied } from './rules';
import { type Ranges, type Text, between, hashOf, readEdit, readText } from './text';
import { older } from './writer';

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
 * device not trusted, whose person may yet be. unknown: a settling names a text the server does not
 * list. closed: this device was away longer than an epoch's secret stays,
 * and waits for a snapshot it can open. gap: entries since are deleted.
 * back: the server's list ends before what this device accepted.
 * deleted: the server had said the document is gone, and lists it again.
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
  | 'deleted'
  | 'outdated';

export interface Stop {
  why: Why;
  version: number;
  /** Whom the entry's own signature names, where it has one. */
  by?: string | undefined;
  /** That person is no longer of the channel. */
  left?: boolean;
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

/** The text a settling names, among a snapshot before it and its
 * objections; undefined when the server lists none with that hash that this
 * device can open and trust. */
export type Chosen = (settling: Entry) => Promise<Text | undefined>;

export interface Followed {
  held: Held;
  /** The hashes of the entries it took, and of all a settling it took comes
   * after: whose texts the one now held may stand in for. */
  line: string[];
  /** The snapshots it took. */
  taken: Entry[];
  /** It took a settling. */
  settled?: boolean;
  changes: Change[];
  stop?: Stop | undefined;
  /** Where it took a snapshot's text on its sealer's word alone, as it
   * could no longer open the edits before: the person is told. */
  trusted?: Stop | undefined;
}

/** Who sealed an entry, where this device could tell. */
export const sealer = (o: OpenedEntry) => ('sender' in o ? o.sender.userId : undefined);

const stop = (why: Why, e: Entry): Stop => ({ why, version: e.version, by: sealer(e.opened) });

/** Why nobody's word stands behind an entry; undefined for one that a
 * device trusted then signed for this very place, and its person sent. Only such an entry changes
 * what this device holds, how it goes on, or whom it asks for a text: any
 * other stops it and does nothing else. */
export function unvouched(e: Entry, documentId: string): Stop | undefined {
  const { opened } = e;
  if (opened.state === 'none') return stop('forged', e);
  const { head } = opened;
  const here =
    head.documentId === documentId &&
    head.version === e.version - 1 &&
    head.ref === e.ref &&
    head.kind === e.kind;
  if (!here) return stop('forged', e);
  if (opened.state === 'unknown') return stop('closed', e);
  const { sender } = opened;
  // Another member sent it: that says nothing of the device that signed it.
  if (e.by !== undefined && e.by !== sender.userId) return stop('forged', e);
  if (!sender.verified) return { ...stop('sender', e), left: opened.left };
  return head.schema > schemaNumber ? stop('outdated', e) : undefined;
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
    const text = await chosen(this.e);
    if (!text) return this.stopped('unknown');
    const followed = await this.#replaced(text, { ...this.held.snapshot, settled: true });
    return { ...followed, settled: true };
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

/** What a vouched entry makes of the document. lost: this device could not
 * read what came between, so a snapshot is not compared with its text,
 * which is older. */
async function take(held: Held, e: Entry, chosen: Chosen, lost = false): Promise<Followed> {
  const { opened } = e;
  if (!('sender' in opened)) return halted(held, stop('forged', e));
  if (opened.state === 'closed' && e.kind !== 'settling') return halted(held, stop('closed', e));
  const taking = new Taking(held, e, opened.at);
  if (e.kind === 'settling') return taking.settling(chosen);
  if (e.kind === 'snapshot') return taking.snapshot(lost);
  return e.kind === 'commit' ? taking.commit() : taking.stopped('forged');
}

/** Takes the next entry, or stops at it. */
async function next(held: Held, e: Entry, documentId: string, chosen: Chosen): Promise<Followed> {
  const stopped = (s: Stop) => halted(held, s);
  if (e.version > held.version + 1) return stopped(stop('gap', e));
  const early = 'at' in e.opened && older(e.opened.at, held.place);
  const no = unvouched(e, documentId);
  // Of an epoch this device was past already it needs no secret to refuse it.
  if (no) return stopped(early && no.why === 'closed' ? stop('order', e) : no);
  if (!follows(e.opened, held.hash)) return stopped(stop('split', e));
  if (early) return stopped(stop('order', e));
  return take(held, e, chosen);
}

/** How this device stands to an entry it did not take. held: it is the one
 * accepted last. lost: from there on it could not open what a trusted device
 * sealed. disputed: it could, and did not take it. */
type Reach = 'held' | 'lost' | 'disputed';

function reachOf(e: Entry, from: readonly Reach[]): Reach {
  if (from.includes('disputed')) return 'disputed';
  const missed = e.opened.state === 'closed' && e.kind !== 'settling';
  return missed || !from.includes('held') ? 'lost' : 'disputed';
}

/**
 * Where a stopped device goes on, at one of the entries from the one it
 * stopped at: a settling, or a snapshot of this device's own text, that
 * follows what it accepted last, over entries that are vouched for. Where
 * all between could not be opened any more, the snapshot is all it can know
 * of the text.
 */
async function resumed(
  held: Held,
  entries: readonly Entry[],
  chosen: Chosen,
): Promise<{ index: number; followed: Followed } | undefined> {
  const reached = new Map<string, Reach>([[held.hash, 'held']]);
  let snapshot: SnapshotTaken | undefined;
  for (const [index, e] of entries.entries()) {
    const from = [...reached].filter(([hash]) => follows(e.opened, hash)).map(([, how]) => how);
    if (from.length === 0 || !('at' in e.opened)) continue;
    reached.set(e.opened.hash, reachOf(e, from));
    if (e.kind === 'commit') continue;
    if (e.kind === 'snapshot') snapshot = snapshotOf(e, e.opened.at);
    const start = e.kind === 'settling' && snapshot ? { ...held, snapshot } : held;
    const followed = await take(
      start,
      e,
      chosen,
      from.every((how) => how === 'lost'),
    );
    if (!followed.stop) return { index, followed };
  }
  return undefined;
}

/** All an entry comes after, by the word of those that are vouched for. */
function before(e: Entry, vouched: readonly Entry[]): string[] {
  const out = new Set(linksOf(e.opened));
  for (const hash of out) {
    const at = vouched.find((x) => x.opened.hash === hash);
    if (at) for (const link of linksOf(at.opened)) out.add(link);
  }
  return [...out];
}

/** What stands for the entries a device passed over: nothing, one version
 * each as the editor counts them. */
const passed = (from: number, to: Entry, entries: readonly Entry[]): Change[] =>
  Array.from({ length: to.version - from - 1 }, (_, i) => {
    const version = from + 1 + i;
    const e = entries.find((x) => x.version === version);
    const { ref, kind, at } = e ?? { ref: `passed-${String(version)}`, kind: 'commit', at: to.at };
    return { version, ref, kind, at, steps: [], by: e && sealer(e.opened) };
  });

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
  const over: Pick<Followed, 'trusted' | 'settled'> = {};
  const so = (end?: Stop): Followed => ({ held, changes, line, taken, ...over, stop: end });
  const rest: readonly Entry[] = entries.filter((e) => e.version > start.version);
  for (let i = 0; i < rest.length; i++) {
    let followed = await next(held, rest[i] as Entry, documentId, chosen);
    if (followed.stop) {
      if (followed.stop.why === 'outdated') return so(followed.stop);
      const { place } = held;
      const vouched = rest
        .slice(i)
        .filter((e) => !unvouched(e, documentId) && 'at' in e.opened && !older(e.opened.at, place));
      const later = await resumed(held, vouched, chosen);
      if (!later) return so(followed.stop);
      const e = vouched[later.index] as Entry;
      ({ followed } = later);
      changes.push(...passed(held.version, e, rest));
      i = rest.indexOf(e);
    }
    const e = rest[i] as Entry;
    // Members chose for all halves the settling comes after, also those
    // another window of this device took.
    if (followed.settled) {
      const vouched = rest.filter((x) => !unvouched(x, documentId));
      line.push(...before(e, vouched));
      over.settled = true;
    }
    ({ held } = followed);
    changes.push(...followed.changes);
    line.push(...followed.line);
    taken.push(...followed.taken);
    if (followed.trusted) over.trusted = followed.trusted;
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
  const { opened } = e;
  if (opened.state === 'unknown') return undefined;
  const no = unvouched(e, documentId);
  if (no) return { stop: no };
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

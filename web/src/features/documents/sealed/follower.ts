// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document as this device follows it: the text it accepted, the
// entries it stopped at, the texts members disagree on, and what it keeps of
// all that between visits. What it seals itself is document.ts.
import type { EngineOps } from '../../encryption';
import { wordsBetween } from '../schema';
import { type Change, type Entry, type Followed, type Stop, begin, follow } from './chain';
import { type Contest, contestOf, editorsOf, opened, openSnapshot } from './contest';
import { History } from './history';
import { type Stood, read, write } from './kept';
import { Placed } from './ranges';
import type { About, SealedServer, StoredEntry } from './server';
import type { Text } from './text';

export type SealedEngine = Pick<
  EngineOps,
  | 'openEntries'
  | 'sealEntry'
  | 'groupPlace'
  | 'documentText'
  | 'keepDocument'
  | 'keepSnapshot'
  | 'forgetDocument'
>;

/** Where a sealed document stands on this device. waiting: it cannot open
 * the text until a member's device seals it for it. */
export type Phase = 'following' | 'waiting' | 'stopped' | 'contested';

export interface Shown {
  phase: Phase;
  stood?: Stood | undefined;
  stop?: Stop | undefined;
  contest?: Contest | undefined;
  /** The entries left out since the page opened, for breaking a rule. */
  dropped: readonly Change[];
  /** Who edited since the contested snapshot, and how often: none of the
   * texts to choose has that. */
  editors: ReadonlyMap<string | undefined, number>;
}

export interface Parts {
  channelId: string;
  documentId: string;
  messageId: string;
  engine: SealedEngine;
  server: SealedServer;
}

export abstract class Follower {
  protected stood: Stood | undefined;
  protected stopped: Stop | undefined;
  protected contest: Contest | undefined;
  #editors: Shown['editors'] = new Map();
  protected waiting = false;
  /** The entries after what this device accepted last, as far as listed. */
  protected ahead: Entry[] = [];
  protected readonly history = new History();
  /** What this window followed since it opened; none when it starts anew,
   * and what the device kept before no longer counts. */
  #line: string[] | undefined = [];
  /** Another window of this device was shown another entry; version is the
   * newest listed as this one found out. Only a settling this window takes
   * ends it, or starting anew: until then it takes nothing more in. */
  protected forked: Stop | undefined;
  /** The server said the document is gone: only the person lets this
   * device take another text under its id. */
  #deleted: Stop | undefined;
  #turn: Promise<unknown> = Promise.resolve();
  readonly #listeners = new Set<() => void>();
  #shown: Shown = { phase: 'waiting', dropped: [], editors: new Map() };

  constructor(protected readonly p: Parts) {}

  /** Does what this device owes the others where it stands now. */
  protected abstract owed(about: About, moved: boolean): Promise<void>;

  // What the page reads, as useSyncExternalStore wants it.

  readonly shown = () => this.#shown;

  readonly subscribe = (listener: () => void) => {
    this.#listeners.add(listener);
    return () => this.#listeners.delete(listener);
  };

  protected tell() {
    const phase = this.contest
      ? 'contested'
      : this.stopped
        ? 'stopped'
        : this.waiting || !this.stood
          ? 'waiting'
          : 'following';
    this.#shown = {
      phase,
      stood: this.stood,
      stop: this.stopped,
      contest: this.contest,
      dropped: this.history.dropped(),
      editors: this.#editors,
    };
    for (const l of this.#listeners) l();
  }

  /** One thing at a time: each depends on the version the last one made. */
  protected next<T>(work: () => Promise<T>): Promise<T> {
    const turn = this.#turn.then(work);
    this.#turn = turn.catch(() => undefined);
    return turn;
  }

  /** Opens the document from what this device kept (`at`, with edits not
   * sent yet), or from the newest snapshot, and brings it up to date. */
  load(at?: unknown): Promise<void> {
    return this.next(async () => {
      const { engine, channelId, documentId } = this.p;
      const last = await engine.documentText(channelId, documentId);
      if (last?.deleted) {
        this.#bury(last.version);
        return;
      }
      const kept = at ?? last?.state;
      this.stood = kept === undefined ? undefined : await read(kept);
      // What a release this page does not know wrote is no other window's.
      this.#line = kept !== undefined && !this.stood ? undefined : [];
      this.history.clear();
      if (this.stood) {
        this.history.stand(this.stood);
        // Readable at once, also while the server cannot be reached.
        this.tell();
      }
      await this.sync(true);
    });
  }

  /** The channel says there is more; `moved` when its group may be in
   * another epoch. */
  heard(moved = false): Promise<void> {
    return this.next(() => this.sync(moved));
  }

  /** Erases the text on this device, as the server says the document is
   * gone; which version it had stays, for the case that it comes back. */
  forget(): Promise<void> {
    return this.next(async () => {
      const { engine, channelId, documentId } = this.p;
      await engine.forgetDocument(channelId, documentId);
      const last = await engine.documentText(channelId, documentId);
      if (last?.deleted) this.#bury(last.version);
    });
  }

  #bury(version: number) {
    this.clear();
    this.#deleted = { why: 'deleted', version };
    this.stopped = this.#deleted;
    this.tell();
  }

  protected async sync(moved = false) {
    if (this.#deleted) return;
    const about = await this.p.server.about();
    if (!this.stood) await this.#begin(about.snapshot);
    await this.catchUp();
    if (this.stood && about.version < this.stood.held.version)
      this.stopped = { why: 'back', version: about.version };
    await this.compare(about.contested);
    this.tell();
    await this.owed(about, moved);
    this.tell();
  }

  async #begin(version: number) {
    const [stored] = await this.p.server.entries(version - 1);
    const [entry] = stored ? await this.open([stored]) : [];
    const started = entry && (await begin(entry, this.p.documentId));
    this.waiting = !started;
    this.stopped = started && 'stop' in started ? started.stop : undefined;
    if (!started || 'stop' in started) return;
    const { held } = started;
    this.ahead = [];
    const stood = { held, placed: new Placed(started.ranges) };
    // Another window opened the document meanwhile: this one goes on from
    // there, and finds out like any other whether the two agree.
    const { engine, channelId, documentId } = this.p;
    const kept = (await this.keep(stood, [held.hash]))
      ? undefined
      : await engine.documentText(channelId, documentId);
    if (kept?.deleted) {
      this.#bury(kept.version);
      return;
    }
    this.stood = (kept && (await read(kept.state))) ?? stood;
    this.history.stand(this.stood);
    if (!kept) await this.#keepSnapshots([entry]);
  }

  protected open(stored: readonly StoredEntry[]) {
    return opened(this.p.engine, this.p.channelId, stored);
  }

  /** Reads all the server lists after what this device accepted. */
  protected async catchUp() {
    if (this.stood) await this.take(await this.#after(this.stood.held.version));
  }

  /** All the server lists after a version. */
  async #after(version: number): Promise<Entry[]> {
    const all: Entry[] = [];
    let after = version;
    for (;;) {
      const page = await this.p.server.entries(after);
      const last = page.at(-1);
      if (!last || last.version <= after) return all;
      all.push(...(await this.open(page)));
      after = last.version;
    }
  }

  /** Follows entries, which start right after what was accepted. */
  protected async take(entries: Entry[]) {
    const stood = this.stood;
    if (!stood) return;
    const followed = await follow(stood.held, entries, this.p.documentId, (settling) =>
      this.#named(settling, entries),
    );
    const { held, changes, stop, taken, trusted } = followed;
    let { placed } = stood;
    for (const c of changes) placed = placed.moved(c.version, c.steps);
    const next = { ...stood, held, placed, split: trusted ?? stood.split };
    const newest = entries.at(-1)?.version ?? 0;
    if (changes.length > 0 && !(await this.#right(next, followed, newest))) {
      this.ahead = entries;
      this.stopped = this.forked;
      return;
    }
    this.stopped = stop ?? this.forked;
    this.stood = next;
    this.history.add(changes);
    this.history.stand(this.stood);
    this.ahead = entries.filter((e) => e.version > held.version);
    await this.#keepSnapshots(taken);
  }

  /** Whether this window may go on to `next`: not where another window of
   * this device took an entry that is none of those. Once that happened,
   * only a settling it takes, after the other window's, lets it go on. */
  async #right(next: Stood, { line, settled }: Followed, newest: number) {
    if ((!this.forked || settled) && (await this.keep(next, line))) {
      this.forked = undefined;
      return true;
    }
    this.forked ??= { why: 'split', version: newest };
    return false;
  }

  /** The text a settling names: among the snapshots before it and their
   * objections. */
  async #named(settling: Entry, entries: readonly Entry[]): Promise<Text | undefined> {
    const names = 'head' in settling.opened ? settling.opened.head.names : undefined;
    const snapshots = entries.filter((e) => e.kind === 'snapshot' && e.version < settling.version);
    const taken = this.stood ? [this.stood.held.snapshot.version] : [];
    for (const version of [...snapshots.map((e) => e.version).reverse(), ...taken]) {
      const contest = await contestOf(this.p, version);
      const option = contest?.options.find((o) => o.hash === names);
      if (option) return option.text;
    }
    return undefined;
  }

  /** Keeps what this device stands at; false where another window of it was
   * shown another entry. */
  protected async keep(stood: Stood, line: readonly string[] = []): Promise<boolean> {
    const { engine, channelId, documentId, messageId } = this.p;
    const { version, hash, text } = stood.held;
    const words = `${text.title}\n${wordsBetween(text.doc, 0, text.doc.content.size)}`;
    const followed = this.#line && [...this.#line, ...line];
    const kept = { channelId, documentId, messageId, version, hash, words, state: write(stood) };
    if (!(await engine.keepDocument(kept, followed))) return false;
    this.#line = followed ?? [hash];
    return true;
  }

  /** Keeps snapshots this device took, the versions a person sees. */
  async #keepSnapshots(taken: readonly Entry[]) {
    const { engine, channelId, documentId } = this.p;
    for (const { version, opened: o } of taken) {
      if (o.state !== 'open') continue;
      const { hash, sender, plain } = o;
      await engine.keepSnapshot({ channelId, documentId, version, hash, sender, plain });
    }
  }

  /** Lets go of all this device accepted, on the person's word. */
  protected clear() {
    this.stood = undefined;
    this.stopped = undefined;
    this.forked = undefined;
    this.#deleted = undefined;
    this.contest = undefined;
    this.waiting = false;
    this.ahead = [];
    this.#line = undefined;
    this.history.clear();
  }

  /** The document at a version, to keep with edits made on it: load()
   * starts from it. */
  at(version: number): unknown {
    return this.history.at(version);
  }

  /** The snapshot whose objections matter to this device now. */
  #disputed(): number | undefined {
    if (this.stopped) return openSnapshot(this.ahead)?.version;
    const taken = this.stood?.held.snapshot;
    return taken && !taken.settled ? taken.version : undefined;
  }

  protected async compare(contested: boolean) {
    const version = contested ? this.#disputed() : undefined;
    const contest = version === undefined ? undefined : await contestOf(this.p, version);
    this.contest = contest && contest.options.length > 1 ? contest : undefined;
    // From the server: what this page followed says nothing of before it
    // was opened.
    const since = this.contest ? await this.#after(this.contest.version) : [];
    this.#editors = editorsOf(since, this.p.documentId);
  }
}

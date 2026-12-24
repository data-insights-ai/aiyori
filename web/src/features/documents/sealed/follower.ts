// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed document as this device follows it: the text it accepted, the
// entries it stopped at, the texts members disagree on, and what it keeps of
// all that between visits. What it seals itself is document.ts.
import type { EngineOps } from '../../encryption';
import { wordsBetween } from '../schema';
import { type Change, type Entry, type Stop, begin, follow, openSnapshot } from './chain';
import { type Contest, contestOf, opened } from './contest';
import { History } from './history';
import { type Stood, read, write } from './kept';
import { Placed } from './ranges';
import type { About, SealedServer, StoredEntry } from './server';
import type { Text } from './text';

export type SealedEngine = Pick<
  EngineOps,
  'openEntries' | 'sealEntry' | 'groupPlace' | 'documentText' | 'keepDocument' | 'keepSnapshot'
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
  /** Who edited since the contested snapshot, and how often. */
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
  protected waiting = false;
  /** The entries after what this device accepted last, as far as listed. */
  protected ahead: Entry[] = [];
  protected readonly history = new History();
  /** It starts anew: what it kept before no longer counts. */
  protected anew = false;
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
      editors: this.history.editors(this.contest?.version ?? Number.POSITIVE_INFINITY),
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
      const kept = at ?? (await engine.documentText(channelId, documentId))?.state;
      this.stood = kept === undefined ? undefined : await read(kept);
      if (this.stood) this.history.stand(this.stood);
      await this.sync(true);
    });
  }

  /** The channel says there is more; `moved` when its group may be in
   * another epoch. */
  heard(moved = false): Promise<void> {
    return this.next(() => this.sync(moved));
  }

  protected async sync(moved = false) {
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
    if (!entry || !started || 'stop' in started) return;
    const { held } = started;
    this.ahead = [];
    this.stood = { held, placed: new Placed(started.ranges) };
    this.history.stand(this.stood);
    await this.keep([entry]);
  }

  protected open(stored: readonly StoredEntry[]) {
    return opened(this.p.engine, this.p.channelId, stored);
  }

  /** Reads all the server lists after what this device accepted. */
  protected async catchUp() {
    if (!this.stood) return;
    const all: Entry[] = [];
    let after = this.stood.held.version;
    for (;;) {
      const page = await this.p.server.entries(after);
      const last = page.at(-1);
      if (!last || last.version <= after) break;
      all.push(...(await this.open(page)));
      after = last.version;
    }
    await this.take(all);
  }

  /** Follows entries, which start right after what was accepted. */
  protected async take(entries: Entry[]) {
    const stood = this.stood;
    if (!stood) return;
    const { held, changes, stop } = await follow(stood.held, entries, this.p.documentId, (hash) =>
      this.#named(hash, entries),
    );
    this.stopped = stop;
    let { placed } = stood;
    for (const c of changes) placed = placed.moved(c.version, c.steps);
    this.history.add(changes);
    this.stood = { ...stood, held, placed };
    this.history.stand(this.stood);
    this.ahead = entries.filter((e) => e.version > held.version);
    if (changes.length > 0) await this.keep(entries.filter((e) => e.version <= held.version));
  }

  /** The text a settling names: among the snapshot before it and that
   * one's objections. */
  async #named(hash: string, entries: readonly Entry[]): Promise<Text | undefined> {
    const settling = entries.find((e) => 'head' in e.opened && e.opened.head.names === hash);
    const before = entries.filter((e) => e.version < (settling?.version ?? 0));
    const version =
      before.findLast((e) => e.kind === 'snapshot')?.version ?? this.stood?.held.snapshot.version;
    const contest = version === undefined ? undefined : await contestOf(this.p, version);
    return contest?.options.find((o) => o.hash === hash)?.text;
  }

  protected async keep(taken: readonly Entry[]) {
    const { engine, channelId, documentId, messageId } = this.p;
    if (!this.stood) return;
    const { held } = this.stood;
    for (const { kind, version, opened: o } of taken)
      if (kind === 'snapshot' && o.state === 'open' && o.sender.verified) {
        const { hash, sender, plain } = o;
        await engine.keepSnapshot({ channelId, documentId, version, hash, sender, plain });
      }
    const words = `${held.text.title}\n${wordsBetween(held.text.doc, 0, held.text.doc.content.size)}`;
    const { version, hash } = held;
    const state = write(this.stood);
    const kept = { channelId, documentId, messageId, version, hash, words, state };
    // Another window of this device was shown another entry here.
    const right = await engine.keepDocument(kept, this.anew);
    this.anew = false;
    if (!right) this.stopped = { why: 'split', version };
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
  }
}

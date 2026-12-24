// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// One sealed document on this device: it follows the server's entries
// (follower.ts), seals this person's, and does what a member's device owes the
// others: a snapshot at each epoch, an objection to one whose text is not
// its own, and after a split a snapshot to compare
// (docs/explanation/documents-and-polls.md, "Documents, sealed").
import type { Node } from '@tiptap/pm/model';

import { ProblemError } from '../../../api/problem';
import { documentSchema } from '../schema';
import { type CommitJson, towards } from '../steps';
import { type Held, type Stop, type Why } from './chain';
import { ends, openSnapshot } from './contest';
import { Follower, type Parts } from './follower';
import type { Stood } from './kept';
import { applied, limits } from './rules';
import type { Written } from './ranges';
import type { About } from './server';
import { writeEdit, writeText } from './text';
import { type Position, Writer, apart, isProblem, older, problem } from './writer';

/** The stops a device answers with its own text, for the others to compare
 * and a person to choose: the rest is not about the text. A sender not
 * trusted may be, once the person says so, and is answered when they left
 * the channel or somebody starts anew. */
const answered: ReadonlySet<Why> = new Set([
  'forged',
  'split',
  'text',
  'snapshot',
  'order',
  'unknown',
]);

const attempts = 4;
/** The most edits an earlier version is restored in: a text is no larger
 * than a few of them. */
const pieces = 64;

export class SealedDocument extends Follower {
  readonly #writer: Writer;
  /** The newest entry this device answered with its own text. */
  #asked = '';
  /** The fork between two windows it answered: once, as its own answer
   * does not end that. */
  #told: Stop | undefined;
  /** The person starts anew: no sender stops this device just now. */
  #anew = false;

  constructor(p: Parts) {
    super(p);
    this.#writer = new Writer(p);
  }

  /** What this device owes the others now. The server may refuse it, as
   * the person may not write here: another member's device does it then. */
  protected async owed(about: About, moved: boolean) {
    try {
      if (this.stopped) await this.#answer(this.stopped);
      else if (about.due) await this.#snapshot();
      else if (moved) await this.#handOver();
    } catch (e) {
      if (isProblem(e, 'document-behind')) await this.catchUp();
      else if (!(e instanceof ProblemError) || e.status >= 500) {
        // Not refused, only not sent: the next time it hears of the document.
        this.#asked = '';
        this.#told = undefined;
        throw e;
      }
    }
  }

  #answers({ why, left }: Stop): boolean {
    return answered.has(why) || (why === 'sender' && (left === true || this.#anew));
  }

  /** Answers a stop with the text this device accepted last: against the
   * newest snapshot while that is open, or else as a snapshot of its own
   * for the others to compare. Once for each newest entry. */
  async #answer(stop: Stop) {
    const newest = this.ahead.at(-1);
    const stood = this.stood;
    if (!stood || !newest || !this.#answers(stop) || this.#asked === newest.opened.hash) return;
    if (this.forked && this.#told === this.forked) return;
    this.#told = this.forked;
    this.#asked = newest.opened.hash;
    const { held } = stood;
    const others = await this.#ends();
    const against = openSnapshot(this.ahead);
    if (!against) {
      this.stood = { ...stood, split: stop };
      await this.#writer.write('snapshot', writeText(held.text, stood.placed.ranges), {
        version: newest.version,
        previous: newest.opened.hash,
        others: [held.hash, ...others],
      });
      await this.catchUp();
      return;
    }
    await this.#writer.write('objection', writeText(held.text, stood.placed.ranges), {
      version: held.version,
      previous: held.hash,
      others,
      names: against.opened.hash,
      against: against.version,
    });
    await this.compare(true);
  }

  /** Where another window of this device was shown another entry: that one
   * too, so the settling comes after both. */
  async #ends(): Promise<string[]> {
    if (!this.forked) return [];
    const { engine, channelId, documentId } = this.p;
    const kept = await engine.documentText(channelId, documentId);
    return kept ? [kept.hash] : [];
  }

  /** Seals the text again once the group is in a later epoch than the last
   * snapshot, so who was added since can open it. */
  async #handOver() {
    const held = this.stood?.held;
    if (!held || !older(held.snapshot.place, await this.p.engine.groupPlace(this.p.channelId)))
      return;
    await this.#writer.write('snapshot', this.#text(), this.#onTop());
    await this.catchUp();
  }

  async #snapshot() {
    if (!this.stood || this.contest) return;
    await this.#writer.write('snapshot', this.#text(), this.#onTop());
    await this.catchUp();
  }

  #text() {
    if (!this.stood) throw new Error('no text');
    return writeText(this.stood.held.text, this.stood.placed.ranges);
  }

  /** The place right after what this device accepted. While a snapshot is
   * contested, the next one names every half, so none is lost. */
  #onTop(): Position {
    if (!this.stood) throw new Error('no text');
    const { version, hash } = this.stood.held;
    const others = this.contest ? apart(ends(this.contest), hash) : [];
    return { version, previous: hash, others };
  }

  /** Whether edits can go: throws the problem the editor waits on. */
  #writing(): Stood {
    if (!this.stood || this.stopped || this.contest || this.waiting)
      throw problem(this.stopped?.why === 'outdated' ? 'document-outdated' : 'document-unsettled');
    return this.stood;
  }

  /** Seals and sends an edit made on the newest version; it answers the
   * version it made. */
  async #edit(ref: string, edit: { steps: unknown[]; title?: string }): Promise<number> {
    const { held } = this.#writing();
    // Every device would leave it out.
    if (!applied(documentSchema, held.text.doc, edit.steps))
      throw new ProblemError(422, 'the edit breaks a rule');
    const plain = writeEdit({ base: held.base, ...edit });
    try {
      const stored = await this.#writer.write('commit', plain, this.#onTop(), {
        ref,
        // Whoever was added since could open the edit, not the text.
        fits: (at) => !older(held.snapshot.place, at),
      });
      if (!stored) {
        await this.#handOver();
        throw problem('document-behind');
      }
      if (stored.version === held.version + 1) await this.take(await this.open([stored]));
      else await this.catchUp();
      return stored.version;
    } catch (e) {
      if (isProblem(e, 'document-unsettled')) await this.sync();
      throw e;
    } finally {
      this.tell();
    }
  }

  /** The server as the editor's session knows it. */
  readonly wire = {
    send: (c: CommitJson) =>
      this.next(async () => {
        const { held } = this.#writing();
        if (c.version !== held.version) throw problem('document-behind');
        await this.#edit(c.ref, { steps: c.steps });
        const made = this.history.made(c.ref);
        if (!made) throw problem('document-behind');
        return made;
      }),
    ordersOnly: true,
    after: async (version: number) => {
      // Edits older than what this page went through cannot be moved here.
      if (!this.history.reaches(version)) throw problem('document-behind');
      if (this.history.since(version).length === 0) await this.heard();
      return this.history.since(version);
    },
  };

  /** Edits the text as it is now, trying again where others were first; it
   * answers the version it made, none where there was nothing to change.
   * `first` is done before each try. */
  #change(
    edit: (held: Held) => { steps: unknown[]; title?: string } | undefined,
    first?: () => Promise<void>,
  ): Promise<number | undefined> {
    return this.next(async () => {
      for (let i = 1; ; i++) {
        try {
          await first?.();
          const made = edit(this.#writing().held);
          return made && (await this.#edit(crypto.randomUUID(), made));
        } catch (e) {
          if (!isProblem(e, 'document-behind') || i === attempts) throw e;
          await this.catchUp();
        }
      }
    });
  }

  async rename(title: string): Promise<void> {
    await this.#change(() => ({ steps: [], title }));
  }

  /** Makes the text that of an earlier version, in as many edits as its size
   * takes; the one it had stays among the versions, and so does what others
   * write between two of them. */
  async restore(doc: Node): Promise<void> {
    let last: number | undefined;
    const kept = () => {
      const { version, snapshot } = this.#writing().held;
      return version === last || version === snapshot.version;
    };
    const keep = async () => {
      if (!kept()) await this.#snapshot();
      if (!kept()) throw problem('document-behind');
    };
    for (let i = 0; i < pieces; i++) {
      last = await this.#change(({ text }) => {
        const fits = (steps: unknown[]) => applied(documentSchema, text.doc, steps) !== undefined;
        const step = towards(text.doc, doc, limits.commit, fits);
        return step && { steps: [step.toJSON()] };
      }, keep);
      if (last === undefined) return;
    }
    throw problem('document-behind');
  }

  /** Chooses one of the contested texts for everyone. */
  settle(hash: string): Promise<void> {
    return this.next(async () => {
      const contest = this.contest;
      const held = this.stood?.held;
      if (!contest || !held) throw problem('document-behind');
      const newest = this.ahead.at(-1);
      const previous = newest?.opened.hash ?? held.hash;
      await this.#writer.write('settling', JSON.stringify({ v: 1 }), {
        version: newest?.version ?? held.version,
        previous,
        others: apart(ends(contest), previous),
        names: hash,
      });
      await this.sync();
    });
  }

  /** The person read that the document had split. */
  acknowledge(): Promise<void> {
    return this.next(async () => {
      if (!this.stood) return;
      this.stood = { ...this.stood, split: undefined };
      await this.keep(this.stood);
      this.tell();
    });
  }

  /** Starts from the newest snapshot, on the person's word: the entries
   * between it and what this device accepted are deleted, so whether the
   * two belong together can no longer be told. Where a sender it does not
   * trust stops it again, it seals the text from before that, so everyone
   * goes on after it; where the newest snapshot is such a sender's, that is
   * the text it had. */
  startAnew(): Promise<void> {
    return this.next(async () => {
      const had = this.stood;
      this.#asked = '';
      this.#anew = true;
      try {
        this.clear();
        await this.sync();
        if (this.stood || !this.stopped || !had) return;
        this.stood = had;
        this.history.stand(had);
        await this.sync();
      } finally {
        this.#anew = false;
      }
    });
  }

  /** Where a comment's words are now, from where it was written. */
  place(comments: readonly Written[]) {
    return this.next(async () => {
      const stood = this.stood;
      if (!stood) return;
      let { placed } = stood;
      const { version, text } = stood.held;
      const now = { version, size: text.doc.content.size };
      for (const c of comments) placed = placed.add(c, now);
      if (placed === stood.placed) return;
      this.stood = { ...stood, placed };
      this.history.stand(this.stood);
      await this.keep(this.stood);
      this.tell();
    });
  }
}

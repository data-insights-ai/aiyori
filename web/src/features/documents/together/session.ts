// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { EditorView } from '@tiptap/pm/view';

import { ProblemError, unanswered } from '../../../api/problem';
import type { DocumentCommit } from '../queries';
import { type CommitJson, readCommit } from '../steps';
import type { Shelf } from './shelf';
import { keep, receive, sendable, standingOf, unsend } from './state';

/** How the text stands with the server. `offline` sends again by itself;
 * the others end the writing: `outdated` until the page is loaded anew
 * (the server has a later release), `behind` when the unsent edits are
 * older than what the server can still move them over, `refused` when it
 * takes no more edits from this person or not this one, `gone` when the
 * document is deleted or no longer the reader's. `held` waits for members to
 * choose between different texts of a sealed document, and goes on then
 * (now). */
export type Standing =
  'saved' | 'saving' | 'offline' | 'held' | 'outdated' | 'behind' | 'refused' | 'gone';

/** The server's word that the document is not there for this person. */
const isGone = (error: unknown) => error instanceof ProblemError && error.is('not-found');

/** Whether a call may succeed later. A 404 without the server's word is a
 * proxy's, which knows nothing of the document. */
function mayPass(error: unknown): boolean {
  if (!(error instanceof ProblemError)) return unanswered(error);
  const { status } = error;
  return status === 429 || status >= 500 || (status === 404 && !isGone(error));
}

const ended: ReadonlySet<Standing> = new Set(['outdated', 'behind', 'refused', 'gone']);

/** The server, as the session needs it. */
export interface Wire {
  send: (commit: CommitJson) => Promise<DocumentCommit>;
  /** The commits after a version, a page of them. */
  after: (version: number) => Promise<readonly DocumentCommit[]>;
  /** It cannot move a commit over others and refuses one made on an older
   * version (a sealed document's). */
  ordersOnly?: boolean;
}

/** The waits between attempts while the server cannot be reached or asks
 * for patience, the last one repeated. */
export const retryAfter = [1000, 2000, 5000, 15_000];

/** How long typing gathers before it is sent, so a word is one commit. */
export const gathers = 300;

/** How long a closed page may still send what was written on it. */
const finishesWithin = 5000;

/** What the session needs of an editor: its view, or what was written on
 * it once the page is closed. */
export type Surface = Pick<EditorView, 'state' | 'dispatch' | 'composing' | 'isDestroyed'>;

/** Whether commits cannot go in now: a word is being composed, which a
 * change to the text would break off. */
const busy = (view: Surface) => view.composing;

/**
 * Writes one document together with the others who have it open: sends this
 * browser's steps a commit at a time, takes in the commits of everyone in
 * their order, its own included, and keeps what the server has not
 * confirmed on this device (Shelf). It never asks the server by the
 * clock: an event of the channel says that there is more (heard).
 */
export class Session {
  standing: Standing = 'saved';
  #pushing: Promise<void> | undefined;
  #fetching = false;
  /** The newest version an event told of. */
  #known = 0;
  #failures = 0;
  #timer: ReturnType<typeof setTimeout> | undefined;
  #keeping: ReturnType<typeof setTimeout> | undefined;
  #closed = false;
  /** Nothing is sent or kept any more. */
  #over = false;
  #surface: () => Surface | undefined;

  constructor(
    surface: () => Surface | undefined,
    private readonly wire: Wire,
    private readonly shelf: Shelf,
    private readonly onStanding: (standing: Standing) => void,
  ) {
    this.#surface = surface;
  }

  /** The person changed the text. */
  changed() {
    if (ended.has(this.standing)) return;
    // Not at every key: it writes the whole document.
    this.#keeping ??= setTimeout(() => {
      this.#save();
    }, gathers);
    if (this.standing === 'saved') this.#set('saving');
    if (!this.#pushing && this.#failures === 0 && this.standing !== 'held') this.#wait(gathers);
  }

  /** The channel says the document has this version; without one, that
   * events may have been missed. */
  heard(version = Number.POSITIVE_INFINITY) {
    this.#known = Math.max(this.#known, version);
    void this.#catchUp();
  }

  /** Tries at once what waits: the connection is back, the person leaves. */
  now() {
    clearTimeout(this.#timer);
    this.#save();
    if (this.standing === 'held') this.#set('saving');
    void this.#push();
  }

  /** What waited for the end of a composition (an input method's word),
   * which a change of the text would break off. */
  composed() {
    void this.#catchUp();
    this.now();
  }

  /** The document is no longer there for this person. */
  end() {
    this.#set('gone');
    this.shelf.clear();
  }

  /** Ends with the page: sends what is left first, a moment long, and
   * leaves on the shelf what did not get through. */
  close(): Promise<void> {
    const view = this.#view();
    this.#save();
    clearTimeout(this.#timer);
    this.#closed = true;
    if (!view || ended.has(this.standing)) {
      this.#over = true;
      return Promise.resolve();
    }
    let { state } = view;
    this.#surface = () => ({
      state,
      dispatch: (tr) => {
        state = state.apply(tr);
      },
      composing: false,
      isDestroyed: false,
    });
    return this.#finish();
  }

  /** What was written goes on as another document (asNew): nothing of it
   * is sent or kept here any more. */
  handOver() {
    this.#over = true;
    clearTimeout(this.#timer);
    clearTimeout(this.#keeping);
    this.shelf.clear();
  }

  /** Another session goes on with the same editor. */
  cancel() {
    this.#over = true;
  }

  async #finish() {
    let late: ReturnType<typeof setTimeout> | undefined;
    const tooLate = new Promise<void>((resolve) => {
      late = setTimeout(resolve, finishesWithin);
    });
    await Promise.race([this.#sendRest(), tooLate]);
    clearTimeout(late);
    this.#over = true;
  }

  async #sendRest() {
    for (;;) {
      const view = this.#view();
      if (this.#over || !view || standingOf(view.state).unconfirmed.length === 0) return;
      await this.#push();
    }
  }

  #view(): Surface | undefined {
    const view = this.#surface();
    return view?.isDestroyed ? undefined : view;
  }

  #wait(ms: number) {
    clearTimeout(this.#timer);
    if (this.#closed) return;
    this.#timer = setTimeout(() => {
      void this.#push();
      void this.#catchUp();
    }, ms);
  }

  /** Sends a commit; one at a time is under way. */
  #push(): Promise<void> {
    this.#pushing ??= this.#send().finally(() => {
      this.#pushing = undefined;
    });
    return this.#pushing;
  }

  async #send() {
    // Not in the same turn: React's development remount closes the page and
    // shows it again at once, and both would send.
    await Promise.resolve();
    const view = this.#view();
    if (!view || this.#over || ended.has(this.standing) || busy(view)) return;
    const next = sendable(view.state, () => crypto.randomUUID());
    if (!next) return;
    if (next.tr) view.dispatch(next.tr);
    this.#save();
    if (this.standing !== 'offline') this.#set('saving');
    try {
      const { version, ref, steps } = next.commit;
      const stored = await this.wire.send({
        version,
        ref,
        steps: steps.map((s): unknown => s.toJSON()),
      });
      this.#failures = 0;
      this.#known = Math.max(this.#known, stored.version);
      this.#take([stored]);
    } catch (error) {
      if (error instanceof ProblemError && error.is('document-behind')) this.#behind();
      else this.#failed(error);
    }
    await this.#catchUp();
    this.#settle();
  }

  /** The commit was made too long ago for the server to move it: once this
   * browser moved its edits over what came since, they go as a new one. */
  #behind() {
    this.#failures = 0;
    this.#known = Number.POSITIVE_INFINITY;
    const view = this.#view();
    view?.dispatch(unsend(view.state));
  }

  async #catchUp() {
    if (this.#fetching || this.#over || ended.has(this.standing)) return;
    this.#fetching = true;
    try {
      while (await this.#fetchMore());
    } catch (error) {
      this.#failed(error);
    } finally {
      this.#fetching = false;
    }
    this.#settle();
  }

  /** Fetches and takes a page of commits; false once there are no more. */
  async #fetchMore(): Promise<boolean> {
    const view = this.#view();
    if (!view || busy(view)) return false;
    const { version } = standingOf(view.state);
    const known = this.#known;
    if (known <= version) return false;
    const commits = await this.wire.after(version);
    this.#failures = 0;
    this.#take(commits);
    const now = this.#view();
    if (!now || busy(now)) return false;
    // Nothing more came: that is the newest there is. Unless an event told
    // of a later one meanwhile.
    if (standingOf(now.state).version === version && this.#known === known) this.#known = version;
    return true;
  }

  /** Takes commits in, in order; one already known, or after a gap, is
   * left out: the next fetch brings what lies between. */
  #take(commits: readonly DocumentCommit[]) {
    const view = this.#view();
    if (!view || this.#over || busy(view)) return;
    for (const c of commits) {
      // Read anew each time: a dispatch replaces the state.
      const { state } = this.#view() ?? view;
      if (c.version !== standingOf(state).version + 1) continue;
      view.dispatch(receive(state, readCommit(state.schema, c), this.wire.ordersOnly));
    }
    this.#save();
  }

  /** Sends what is left, or says that everything is saved. */
  #settle() {
    const view = this.#view();
    if (!view || this.#failures > 0 || ended.has(this.standing)) return;
    if (standingOf(view.state).unconfirmed.length === 0) this.#set('saved');
    else if (this.standing !== 'held') this.#wait(gathers);
  }

  #failed(error: unknown) {
    if (this.#closed) {
      if (isGone(error)) this.shelf.clear();
      this.#over = true;
      return;
    }
    if (error instanceof ProblemError && error.is('document-unsettled')) {
      clearTimeout(this.#timer);
      this.#set('held');
      return;
    }
    if (mayPass(error)) {
      const wait = retryAfter[Math.min(this.#failures, retryAfter.length - 1)] ?? 0;
      this.#failures += 1;
      this.#set('offline');
      this.#wait(wait);
      return;
    }
    if (!(error instanceof ProblemError)) {
      // A commit that does not fit what this browser holds: only loading
      // the document anew helps, and trying again would not.
      this.#set('behind');
      throw error;
    }
    if (error.is('document-outdated') || error.is('document-newer')) this.#set('outdated');
    else if (error.is('document-behind')) this.#set('behind');
    else if (isGone(error)) this.end();
    else this.#set('refused');
  }

  #save() {
    clearTimeout(this.#keeping);
    this.#keeping = undefined;
    const view = this.#view();
    if (!view || this.#over || this.standing === 'gone') return;
    if (standingOf(view.state).unconfirmed.length === 0) this.shelf.clear();
    else this.shelf.put(keep(view.state));
  }

  #set(standing: Standing) {
    if (this.standing === standing || this.#closed) return;
    this.standing = standing;
    this.onStanding(standing);
  }
}

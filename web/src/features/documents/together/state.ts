// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  type EditorState,
  Plugin,
  PluginKey,
  Selection,
  TextSelection,
  type Transaction,
} from '@tiptap/pm/state';
import { Mapping, ReplaceStep, Step } from '@tiptap/pm/transform';
import type { Node, Schema } from '@tiptap/pm/model';

import { applySteps, type Commit, type CommitJson, moveOver, readCommit } from '../steps';

/** A step of this browser that the server has not confirmed. */
export interface Unconfirmed {
  step: Step;
  /** Undoes it, on the document it made. */
  inverted: Step;
  /** The commit that carried it to the server, once one did. */
  ref?: string | undefined;
}

/** Where this browser stands: the last version it has, the document as
 * the server confirmed it there, and its own steps on top of it, which
 * make the document on screen. */
export interface Standing {
  version: number;
  confirmed: Node;
  unconfirmed: readonly Unconfirmed[];
  /** The commit under way: sent again as it is until it comes back, since
   * an answer that got lost may have been a yes. */
  sending?: Commit | undefined;
}

const key = new PluginKey<Standing>('together');

/** The plugin that keeps the standing. Typing adds unconfirmed steps; only
 * receive and sendable replace the standing as a whole. */
export function together(start: { version: number; confirmed: Node }): Plugin<Standing> {
  return new Plugin<Standing>({
    key,
    state: {
      init: () => ({ ...start, unconfirmed: [] }),
      apply(tr, standing) {
        const next = tr.getMeta(key) as Standing | undefined;
        if (next) return next;
        if (!tr.docChanged) return standing;
        const added = tr.steps.map((step, i) => ({
          step,
          inverted: step.invert(tr.docs[i] as Node),
        }));
        return { ...standing, unconfirmed: [...standing.unconfirmed, ...added] };
      },
    },
    // Undo must move its steps over others', so it may not merge them.
    historyPreserveItems: true,
  });
}

export const standingOf = (state: EditorState): Standing => {
  const s = key.getState(state);
  if (!s) throw new Error('the editor does not write together');
  return s;
};

/** Whether a transaction came from the session, not from the person. */
export const fromServer = (tr: Transaction): boolean => tr.getMeta(key) !== undefined;

/** A plugin that corrects the text after an edit (a table's missing cell),
 * for this browser's own edits alone: every browser would correct an edit
 * of someone else, each with a step of its own, and then those. */
export function ownEditsOnly(plugin: Plugin): Plugin {
  const append = plugin.spec.appendTransaction;
  if (!append) return plugin;
  return new Plugin({
    ...plugin.spec,
    appendTransaction: (trs, old, state) =>
      trs.some(fromServer) ? null : append.call(plugin, trs, old, state),
  });
}

/** Where a position of the screen is in the confirmed document, and back:
 * what a caret of this browser and of others is told in. */
export function toConfirmed(state: EditorState, pos: number, side = -1): number {
  const undone = new Mapping(
    [...standingOf(state).unconfirmed].reverse().map((u) => u.step.getMap().invert()),
  );
  return undone.map(pos, side);
}

export function toScreen(state: EditorState, pos: number, side = -1): number {
  const { unconfirmed, confirmed } = standingOf(state);
  const own = new Mapping(unconfirmed.map((u) => u.step.getMap()));
  return own.map(Math.min(pos, confirmed.content.size), side);
}

/** Sets the standing without changing the document. */
const restand = (tr: Transaction, standing: Standing) =>
  tr.setMeta(key, standing).setMeta('addToHistory', false);

/** The most steps of one commit, and about how large one gets: under what
 * the workspace's policy lets a commit be unless an admin lowered it. */
export const maxSteps = 100;
export const maxBytes = 200_000;

const bytes = new TextEncoder();
export const sizeOf = (json: unknown) => bytes.encode(JSON.stringify(json)).length;

/** How many of the steps go in one commit: one at least. */
function fitting(own: readonly Unconfirmed[]): number {
  let size = 0;
  const over = own.slice(0, maxSteps).findIndex((u) => {
    size += sizeOf(u.step);
    return size > maxBytes;
  });
  return over < 0 ? Math.min(own.length, maxSteps) : Math.max(over, 1);
}

/** The commit to send now, and the transaction that remembers it as sent;
 * undefined when everything is confirmed. */
export function sendable(
  state: EditorState,
  ref: () => string,
): { commit: Commit; tr?: Transaction } | undefined {
  const at = standingOf(state);
  if (at.sending) return { commit: at.sending };
  if (at.unconfirmed.length === 0) return undefined;
  const steps = at.unconfirmed.slice(0, fitting(at.unconfirmed));
  const commit = { version: at.version, ref: ref(), steps: steps.map((u) => u.step) };
  const unconfirmed = at.unconfirmed.map((u, i) =>
    i < steps.length ? { ...u, ref: commit.ref } : u,
  );
  return { commit, tr: restand(state.tr, { ...at, unconfirmed, sending: commit }) };
}

/** Gives up the commit under way: its steps go in a new one, unless it
 * comes back after all (they keep its ref until then). */
export function unsend(state: EditorState): Transaction {
  const at = standingOf(state);
  return restand(state.tr, { ...at, sending: undefined });
}

/**
 * Takes the next commit of the server into the editor.
 *
 * The document that must result is worked out from the confirmed one, by
 * the server's rule (moveOver). The screen gets there by undoing the own
 * steps, applying the others' and redoing the own ones, which keeps the
 * caret and the undo history in place; since undoing a step does not
 * always restore what was there, the result is compared with the right one
 * and the difference corrected.
 *
 * In a sealed document the server cannot move steps and refused the commit
 * under way as soon as another came first (ordersOnly): it is made anew.
 */
export function receive(state: EditorState, commit: Commit, ordersOnly = false): Transaction {
  const at = standingOf(state);
  if (commit.version !== at.version + 1) return state.tr;
  const confirmed = applySteps(at.confirmed, commit.steps);
  const own = commit.ref === at.sending?.ref || at.unconfirmed.some((u) => u.ref === commit.ref);
  // By the commit's ref, never by their number: the server may have
  // dropped another of them than this browser did meanwhile.
  const sent = own ? at.unconfirmed.filter((u) => u.ref === commit.ref) : [];
  const rest = own ? at.unconfirmed.filter((u) => u.ref !== commit.ref) : at.unconfirmed;
  const moved =
    own && sameSteps(sent, commit.steps)
      ? {
          doc: applySteps(
            confirmed,
            rest.map((u) => u.step),
          ),
          unconfirmed: [...rest],
        }
      : moveRest(confirmed, sent, rest, commit.steps);
  let { unconfirmed } = moved;
  if (ordersOnly && !own) unconfirmed = unconfirmed.map((u) => ({ ...u, ref: undefined }));
  const tr = onScreen(state, at, commit, own);
  correct(tr, moved.doc);
  selectSomething(tr);
  const sending = own || ordersOnly ? undefined : at.sending;
  // The link rule makes links of the person's own words only.
  return tr.setMeta('preventAutolink', true).setMeta(key, {
    version: commit.version,
    confirmed,
    unconfirmed,
    sending,
  } satisfies Standing);
}

const sameSteps = (a: readonly Unconfirmed[], b: readonly Step[]) =>
  a.length === b.length && a.every((u, i) => JSON.stringify(u.step) === JSON.stringify(b[i]));

/** Moves the steps after the sent ones over what the server made of those,
 * or over someone else's commit when none came back. */
function moveRest(
  confirmed: Node,
  sent: readonly Unconfirmed[],
  rest: readonly Unconfirmed[],
  others: readonly Step[],
): { doc: Node; unconfirmed: Unconfirmed[] } {
  const steps = (us: readonly Unconfirmed[]) => us.map((u) => u.step);
  const { doc, kept } = moveOver(confirmed, steps(rest), others, steps(sent));
  return {
    doc,
    unconfirmed: kept.map(({ index, step, before }) => ({
      step,
      inverted: step.invert(before),
      ref: rest[index]?.ref,
    })),
  };
}

/** The mapping's method that pairs a step with its undoing, which
 * prosemirror-collab uses as well and the types leave out. */
type MirroredMapping = Mapping & { setMirror: (n: number, m: number) => void };

/** The transaction that shows a commit: nothing for the own one, which is
 * on screen; for another the own steps undone, its steps, and the own ones
 * again, as the undo history expects it ("rebased"). */
function onScreen(state: EditorState, at: Standing, commit: Commit, own: boolean): Transaction {
  const tr = state.tr.setMeta('addToHistory', false);
  if (own) return tr;
  const { unconfirmed } = at;
  try {
    for (const u of [...unconfirmed].reverse()) tr.step(u.inverted);
    for (const s of commit.steps) tr.step(s);
    unconfirmed.forEach((u, i) => {
      const back = unconfirmed.length - i;
      const moved = u.step.map(tr.mapping.slice(back));
      if (moved && !tr.maybeStep(moved).failed)
        (tr.mapping as MirroredMapping).setMirror(back - 1, tr.steps.length - 1);
    });
  } catch {
    // An own step that cannot be undone here: the correction does it all.
    return state.tr.setMeta('addToHistory', false);
  }
  if (unconfirmed.length === 0) keepCaretBefore(state, tr);
  return tr.setMeta('rebased', unconfirmed.length);
}

/** Leaves a caret where it is when someone else types right at it: their
 * text goes behind it. Not with own steps under way, whose text the caret
 * must stay behind. */
function keepCaretBefore(state: EditorState, tr: Transaction) {
  const { selection } = state;
  if (!(selection instanceof TextSelection)) return;
  const at = (pos: number) => tr.doc.resolve(tr.mapping.map(pos, -1));
  tr.setSelection(TextSelection.between(at(selection.anchor), at(selection.head), -1));
}

/** Whether the mapped selection is one; reading one that is none throws. */
function hasSelection(tr: Transaction): boolean {
  try {
    return tr.selection.from >= 0;
  } catch {
    return false;
  }
}

/** Keeps a selection that is one: a selected block (a divider) the steps
 * took away and did not put back leaves none, and reading it throws. */
function selectSomething(tr: Transaction) {
  if (!hasSelection(tr)) tr.setSelection(Selection.near(tr.doc.resolve(0)));
}

/** Replaces what differs between the screen and the document it must show. */
function correct(tr: Transaction, doc: Node) {
  const from = tr.doc.content.findDiffStart(doc.content);
  const to = tr.doc.content.findDiffEnd(doc.content);
  if (from === null || to === null) return;
  // The same text can count for the start and for the end: apart again.
  const overlap = Math.max(0, from - Math.min(to.a, to.b));
  tr.step(new ReplaceStep(from, to.a + overlap, doc.slice(from, to.b + overlap)));
}

/** The standing as this device keeps it, over a reload and offline. */
export interface Kept {
  version: number;
  confirmed: unknown;
  steps: { step: unknown; ref?: string | undefined }[];
  sending?: CommitJson | undefined;
}

export function keep(state: EditorState): Kept {
  const { version, confirmed, unconfirmed, sending } = standingOf(state);
  return {
    version,
    confirmed: confirmed.toJSON() as unknown,
    steps: unconfirmed.map((u) => ({ step: u.step.toJSON() as unknown, ref: u.ref })),
    sending: sending && { ...sending, steps: sending.steps.map((s) => s.toJSON() as object) },
  };
}

/** Whether this release can go on from what was kept: another one may
 * have kept nodes or steps this one does not know. */
export function readable(schema: Schema, kept: Kept): boolean {
  try {
    const confirmed = schema.nodeFromJSON(kept.confirmed);
    confirmed.check();
    applySteps(
      confirmed,
      kept.steps.map((s) => Step.fromJSON(schema, s.step)),
    );
    if (kept.sending) readCommit(schema, kept.sending);
    return true;
  } catch {
    return false;
  }
}

/** Puts the kept steps back on an editor started from the kept version. */
export function resume(state: EditorState, kept: Kept): Transaction {
  const { schema } = state;
  const tr = state.tr;
  for (const s of kept.steps) tr.step(Step.fromJSON(schema, s.step));
  const unconfirmed = tr.steps.map((step, i) => ({
    step,
    inverted: step.invert(tr.docs[i] as Node),
    ref: kept.steps[i]?.ref,
  }));
  const sending = kept.sending && readCommit(schema, kept.sending);
  return restand(tr, { ...standingOf(state), unconfirmed, sending });
}

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The rule that moves steps over others' (docs/explanation/documents-and-polls.md,
// "Writing together"), the same as the server's (engine.Doc.Commit
// in internal/modules/documents). After @stepwisehq/prosemirror-collab-commit
// (MIT, Stepwise), which is after prosemirror-collab (MIT, Marijn Haverbeke
// and others).
import { Fragment, type Node, type Schema, Slice } from '@tiptap/pm/model';
import { Mapping, ReplaceStep, Step, Transform } from '@tiptap/pm/transform';

/** The steps one sender sent together, as the version they made. */
export interface Commit {
  version: number;
  /** The sender's name for it, so one sent twice counts once. */
  ref: string;
  steps: readonly Step[];
}

/** A commit as the API has it. */
export interface CommitJson {
  version: number;
  ref: string;
  steps: unknown[];
}

export const readCommit = (schema: Schema, c: CommitJson): Commit => ({
  version: c.version,
  ref: c.ref,
  steps: c.steps.map((s) => Step.fromJSON(schema, s)),
});

/** What moving left of the steps: the document they made, and each step
 * that still fits with the place it had among those given. */
export interface Moved {
  doc: Node;
  kept: { index: number; step: Step; before: Node }[];
}

/**
 * Moves own steps, made on a document, over the steps others made on the
 * same one, and applies them to doc, which holds the others'. A step whose
 * place is gone, or that no longer fits, is dropped: by everyone alike.
 * under are steps own ones were made on top of, which are among others by
 * now, as the server moved them.
 */
export function moveOver(
  doc: Node,
  own: readonly Step[],
  others: readonly Step[],
  under: readonly Step[] = [],
): Moved {
  const mapping = new Mapping([...under, ...own].reverse().map((s) => s.getMap().invert()));
  for (const s of others) mapping.appendMap(s.getMap());
  const tr = new Transform(doc);
  const kept: Moved['kept'] = [];
  own.forEach((step, index) => {
    const moved = step.map(mapping.slice(own.length - index));
    const before = tr.doc;
    if (!moved || tr.maybeStep(moved).failed) return;
    mapping.appendMap(moved.getMap(), own.length - index - 1);
    kept.push({ index, step: moved, before });
  });
  return { doc: tr.doc, kept };
}

/** The step that makes one document of another: only what differs, or all
 * of it where the two do not fit into each other there. */
export function replacing(from: Node, to: Node): Step | undefined {
  const start = from.content.findDiffStart(to.content);
  const end = from.content.findDiffEnd(to.content);
  if (start === null || end === null) return undefined;
  // The same text can count for the start and for the end: apart again.
  const overlap = Math.max(0, start - Math.min(end.a, end.b));
  const step = new ReplaceStep(start, end.a + overlap, to.slice(start, end.b + overlap));
  if (step.apply(from).doc?.eq(to)) return step;
  return new ReplaceStep(0, from.content.size, new Slice(to.content, 0, 0));
}

/** The blocks two documents end with alike. */
function bothEndWith(a: Node, b: Node): readonly Node[] {
  let n = 0;
  while (n < a.childCount && b.children.at(-1 - n)?.eq(a.child(a.childCount - 1 - n))) n++;
  return b.children.slice(b.childCount - n);
}

/** The next step on the way from one document to another whose steps hold at
 * most so many bytes: all of it where that fits, or else as much of what
 * differs, from the front, as does and `fits` allows. What both end with
 * stays. Undefined once they are the same. */
export function towards(
  from: Node,
  to: Node,
  most: number,
  fits: (steps: unknown[]) => boolean,
): Step | undefined {
  const whole = replacing(from, to);
  const small = (s: Step) => new TextEncoder().encode(JSON.stringify([s.toJSON()])).length <= most;
  if (!whole || small(whole)) return whole;
  const start = from.content.findDiffStart(to.content) ?? 0;
  const rest = bothEndWith(from, to);
  const reach = to.content.size - rest.reduce((n, c) => n + c.nodeSize, 0) - start;
  for (let far = reach; far > 0; far = Math.floor(far * 0.7)) {
    // Not every place is one to stop at: a cell short, or half a character.
    for (let pos = start + far; pos > start && pos > start + far - 16; pos--) {
      if (/[\uD800-\uDBFF]$/.test(to.textBetween(Math.max(0, pos - 2), pos))) continue;
      const part = to.copy(to.content.cut(0, pos).append(Fragment.from(rest)));
      const step = replacing(from, part);
      if (step && !small(step)) break;
      if (step && fits([step.toJSON()])) return step;
    }
  }
  return whole;
}

/** Applies steps that are known to fit. */
export function applySteps(doc: Node, steps: readonly Step[]): Node {
  const tr = new Transform(doc);
  for (const s of steps) tr.step(s);
  return tr.doc;
}

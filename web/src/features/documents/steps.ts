// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The rule that moves steps over others' (docs/explanation/documents-and-polls.md,
// "Writing together"), the same as the server's (engine.Doc.Commit
// in internal/modules/documents). After @stepwisehq/prosemirror-collab-commit
// (MIT, Stepwise), which is after prosemirror-collab (MIT, Marijn Haverbeke
// and others).
import type { Node, Schema } from '@tiptap/pm/model';
import { Mapping, Step, Transform } from '@tiptap/pm/transform';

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

/** Applies steps that are known to fit. */
export function applySteps(doc: Node, steps: readonly Step[]): Node {
  const tr = new Transform(doc);
  for (const s of steps) tr.step(s);
  return tr.doc;
}

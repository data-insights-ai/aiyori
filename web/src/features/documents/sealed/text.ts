// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a sealed document's entries say inside their ciphertext: a commit
// the steps, a snapshot or an objection the whole text, the title with it
// as the server must not read it either; and the hash two devices compare
// their texts by.
import type { Node } from '@tiptap/pm/model';
import type { Step } from '@tiptap/pm/transform';

import { digestOf } from '../../encryption';
import { documentSchema } from '../schema';
import { replacing } from '../steps';
import { isTitle, shallow, sound } from './rules';

/** A document's text: its title and its tree. */
export interface Text {
  title: string;
  doc: Node;
}

/** Where comments stand: the words each one's message is on. */
export type Ranges = Record<string, [from: number, to: number]>;

const written = ({ title, doc }: Text) => ({ title, doc: doc.toJSON() as unknown });

/** The hash of a text: every device writes the same tree the same way. */
export const hashOf = (text: Text): Promise<string> =>
  digestOf(new TextEncoder().encode(JSON.stringify(written(text))));

/** The step from one text to another, as a commit's. */
export function between(from: Text, to: Text): Step[] {
  const step = replacing(from.doc, to.doc);
  return step ? [step] : [];
}

/** A commit's plaintext: the hash of the text it was made on, its steps,
 * and the new title when it renames. */
export interface Edit {
  base: string;
  steps: unknown[];
  title?: string | undefined;
}

export const writeEdit = (e: Edit) => JSON.stringify({ v: 1, ...e });

export const writeText = (text: Text, ranges: Ranges = {}) =>
  JSON.stringify({ v: 1, ...written(text), ranges });

function parsed(plain: string): Record<string, unknown> | undefined {
  if (!shallow(plain)) return undefined;
  try {
    const p = JSON.parse(plain) as unknown;
    return p !== null && typeof p === 'object' && (p as { v?: unknown }).v === 1
      ? (p as Record<string, unknown>)
      : undefined;
  } catch {
    return undefined;
  }
}

/** A commit's edit; undefined for what is none. */
export function readEdit(plain: string): Edit | undefined {
  const p = parsed(plain);
  if (!p || typeof p.base !== 'string' || !Array.isArray(p.steps)) return undefined;
  if (p.title !== undefined && !isTitle(p.title)) return undefined;
  return { base: p.base, steps: p.steps, title: p.title };
}

/** The text of a snapshot or an objection, with where its writer's comments
 * stood; undefined for what is none. */
export function readText(plain: string): (Text & { ranges: Ranges }) | undefined {
  const p = parsed(plain);
  if (!p || !isTitle(p.title)) return undefined;
  try {
    const doc = documentSchema.nodeFromJSON(p.doc);
    if (!sound(doc)) return undefined;
    return { title: p.title, doc, ranges: readRanges(p.ranges, doc.content.size) };
  } catch {
    return undefined;
  }
}

/** Whether a range is one of a text of this size. A member's device says
 * where a comment stands, and the editor throws at a place that is not
 * there. */
export const within = (r: unknown, size: number): r is Ranges[string] => {
  if (!Array.isArray(r) || !r.every(Number.isInteger)) return false;
  const [from, to] = r as number[];
  return from !== undefined && to !== undefined && from >= 0 && from <= to && to <= size;
};

/** The ranges among what was given that a text of this size has. */
export function readRanges(given: unknown, size: number): Ranges {
  const out: Ranges = {};
  for (const [id, r] of Object.entries((given ?? {}) as Record<string, unknown>)) {
    if (within(r, size)) out[id] = [r[0], r[1]];
  }
  return out;
}

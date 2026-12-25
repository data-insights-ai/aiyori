// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What a sealed document may hold, held to by every device as the server
// cannot (docs/explanation/documents-and-polls.md, "Documents, sealed"): the
// rules of internal/modules/documents/internal/engine (rules.go) with their
// defaults, whatever the admins set. Devices must decide alike, so nothing
// here may depend on time, on settings or on which modules are on, and a
// change of a rule needs a new schema number.
import type { Node, Schema } from '@tiptap/pm/model';
import { Step, Transform } from '@tiptap/pm/transform';

import {
  aligns,
  callouts,
  depth,
  language,
  listTypes,
  maxDepth,
  mentioned,
  safeHref,
} from '../accepted';

export const limits = {
  /** Steps in a commit. */
  steps: 200,
  /** Bytes of a commit's steps. */
  commit: 256 * 1024,
  /** Bytes and blocks of a document. */
  bytes: 2 * 1024 * 1024,
  blocks: 2000,
  /** Characters of a title. */
  title: 200,
  /** Bytes of a text attribute, and of a live block's parameters. */
  attribute: 2048,
  params: 4096,
} as const;

/** The JSON nesting of the deepest tree within a step: a parser that calls
 * itself per level would give up at another depth on each device. */
const maxNesting = 2 * maxDepth + 12;

const encoder = new TextEncoder();
export const bytesOf = (s: string) => encoder.encode(s).length;

/** Whether JSON nests no deeper than a document's can. */
export function shallow(json: string): boolean {
  let level = 0;
  let quoted = false;
  for (let i = 0; i < json.length; i++) {
    const c = json[i];
    if (quoted) {
      if (c === '\\') i++;
      else if (c === '"') quoted = false;
    } else if (c === '"') quoted = true;
    else if (c === '{' || c === '[') {
      if (++level > maxNesting) return false;
    } else if (c === '}' || c === ']') level--;
  }
  return true;
}

/** Whether a title is one: as the server takes it for a plain document. */
export const isTitle = (t: unknown): t is string =>
  typeof t === 'string' &&
  t === t.trim().replace(/\s+/gu, ' ') &&
  t !== '' &&
  Array.from(t).length <= limits.title &&
  !/\p{Cc}/u.test(t);

type Rule = (v: unknown) => boolean;

const whole =
  (from: number, to: number): Rule =>
  (v) =>
    Number.isInteger(v) && (v as number) >= from && (v as number) <= to;
const oneOf =
  (...of: readonly unknown[]): Rule =>
  (v) =>
    of.includes(v);
const matching =
  (re: RegExp): Rule =>
  (v) =>
    typeof v === 'string' && re.test(v);
const orNone =
  (rule: Rule): Rule =>
  (v) =>
    v === null || rule(v);
const widths: Rule = (v) => Array.isArray(v) && v.length <= 100 && v.every(whole(0, 10_000));

const cell: Record<string, Rule> = {
  colspan: whole(1, 100),
  rowspan: whole(1, 1000),
  colwidth: orNone(widths),
  align: orNone(oneOf(...aligns)),
};

const nodeRules: Record<string, Record<string, Rule>> = {
  heading: { level: whole(1, 3) },
  codeBlock: { language: orNone(matching(language)) },
  orderedList: { start: whole(0, 1e9), type: orNone(oneOf(...listTypes)) },
  taskItem: { checked: oneOf(true, false) },
  callout: { kind: oneOf(...callouts) },
  mention: { id: matching(mentioned) },
  tableCell: cell,
  tableHeader: cell,
  // Its form alone: which kinds there are differs with a server's modules.
  liveBlock: {
    kind: matching(/^[a-z][a-zA-Z0-9-]{0,63}$/),
    params: (v) => bytesOf(JSON.stringify(v)) <= limits.params,
  },
};

const markRules: Record<string, Record<string, Rule>> = {
  link: {
    href: (v) => typeof v === 'string' && safeHref(v),
    target: oneOf(null, '_blank'),
    rel: oneOf(null, 'noopener noreferrer nofollow'),
    class: oneOf(null),
    title: oneOf(null),
  },
};

function kept(rules: Record<string, Rule> | undefined, attrs: Node['attrs']): boolean {
  for (const [name, rule] of Object.entries(rules ?? {}))
    if (!rule((attrs[name] ?? null) as unknown)) return false;
  return Object.values(attrs).every((v) => typeof v !== 'string' || bytesOf(v) <= limits.attribute);
}

/** The nodes found good: a commit makes few new ones, and nodes never
 * change. */
const good = new WeakSet<Node>();

function check(n: Node): boolean {
  if (good.has(n)) return true;
  if (!n.marks.every((m) => kept(markRules[m.type.name], m.attrs))) return false;
  if (!kept(nodeRules[n.type.name], n.attrs)) return false;
  for (const c of n.children) if (!check(c)) return false;
  good.add(n);
  return true;
}

/** Whether the schema and the rules for values hold for a whole tree. */
export function sound(doc: Node): boolean {
  try {
    if (doc.type !== doc.type.schema.topNodeType) return false;
    doc.check();
    return check(doc);
  } catch {
    return false;
  }
}

function blocks(doc: Node): number {
  let n = 0;
  doc.descendants((c) => {
    if (c.isBlock) n++;
  });
  return n;
}

const within = (before: number, after: number, limit: number) => after <= limit || after <= before;

/** The document after a commit's steps; undefined where the commit breaks a
 * rule, so everyone drops it as a whole. One that shrinks a document past
 * its bound is taken. */
export function applied(
  schema: Schema,
  before: Node,
  steps: unknown,
): { doc: Node; steps: Step[] } | undefined {
  if (!Array.isArray(steps) || steps.length > limits.steps) return undefined;
  if (bytesOf(JSON.stringify(steps)) > limits.commit) return undefined;
  try {
    const read = steps.map((s) => Step.fromJSON(schema, s));
    const tr = new Transform(before);
    for (const s of read) tr.step(s);
    const { doc } = tr;
    if (!sound(doc) || !within(depth(before), depth(doc), maxDepth)) return undefined;
    if (!within(blocks(before), blocks(doc), limits.blocks)) return undefined;
    const size = (d: Node) => bytesOf(JSON.stringify(d.toJSON()));
    return within(size(before), size(doc), limits.bytes) ? { doc, steps: read } : undefined;
  } catch {
    return undefined;
  }
}

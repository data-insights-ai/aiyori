// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Edits at random, by a seed: what people do to a document, for the tests
// of writing together.
import type { Node } from '@tiptap/pm/model';
import { EditorState, type Transaction } from '@tiptap/pm/state';
import type { Step } from '@tiptap/pm/transform';

import { documentSchema as schema } from '../schema';

/** Numbers from 0 to 1 that a seed repeats (mulberry32). */
export const seeded = (seed: number) => {
  let s = seed;
  return () => {
    s = (s + 0x6d2b79f5) | 0;
    let t = Math.imul(s ^ (s >>> 15), 1 | s);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
};

const words = ['Hallo', 'Straße', '数据', '👩‍👩‍👧', '😀', 'e\u0301', 'plan ', ' x', 'عربي', '<b>&'];
const text = (s: string) => schema.text(s);
const node = (name: string, attrs: Record<string, unknown> | null, ...content: Node[]) =>
  schema.node(name, attrs, content);
const p = (...content: Node[]) => node('paragraph', null, ...content);

const blocks = (word: string): Node[] => [
  p(text(word), text(' neu')),
  node('heading', { level: 2 }, text(word)),
  node('codeBlock', { language: 'go' }, text('a\nb')),
  node(
    'bulletList',
    null,
    node('listItem', null, p(text('eins'))),
    node('listItem', null, p(text('zwei'))),
  ),
  node('taskList', null, node('taskItem', { checked: true }, p(text(word)))),
  node('callout', { kind: 'warning' }, p(text(word))),
  node('horizontalRule', null),
  node('liveBlock', { kind: 'entries', params: { kind: 'decision', of: [word, 1] } }),
  node(
    'table',
    null,
    node('tableRow', null, node('tableHeader', null, p(text('k'))), node('tableCell', null, p())),
  ),
];

const marks = (n: number) => [
  schema.mark('bold'),
  schema.mark('italic'),
  schema.mark('code'),
  schema.mark('link', { href: `https://example.org/${String(n)}` }),
];

/** Whether a step would cut an emoji in two: no browser puts a caret there,
 * and the server refuses it. */
function cuts(doc: Node, step: Step): boolean {
  const { from, to, pos } = step.toJSON() as Record<string, number | undefined>;
  return [from, to, pos].some((at) => {
    const code = at === undefined ? 0 : (doc.resolve(at).nodeAfter?.text?.charCodeAt(0) ?? 0);
    return code >= 0xdc00 && code <= 0xdfff;
  });
}

interface Line {
  at: number;
  size: number;
  code: boolean;
}

/** Where an edit happens and what it draws from. */
interface Place {
  tr: Transaction;
  doc: Node;
  random: () => number;
  below: (n: number) => number;
  /** The places between the document's blocks. */
  gaps: readonly number[];
  line: Line;
  /** A caret and a stretch in the line. */
  into: number;
  from: number;
  to: number;
}

const pick = <T>(p: Place, of: readonly T[]) => of[p.below(of.length)] as T;

const typing = (p: Place) => p.tr.insertText(pick(p, words), p.into);

/** What people do, each as often as it stands here. */
const edits: readonly ((p: Place) => unknown)[] = [
  typing,
  typing,
  typing,
  ({ tr, line, from, to }) => line.size > 1 && tr.delete(from, to),
  (p) => {
    const mark = pick(p, marks(p.below(9)));
    if (p.line.size <= 1 || p.line.code) return;
    if (p.random() < 0.7) p.tr.addMark(p.from, p.to, mark);
    else p.tr.removeMark(p.from, p.to, mark.type);
  },
  (p) => p.tr.insert(pick(p, p.gaps), pick(p, blocks(pick(p, words)))),
  ({ tr, doc, below, gaps }) => {
    const i = below(doc.childCount);
    if (doc.childCount > 3) tr.delete(gaps[i] as number, gaps[i + 1] as number);
  },
  ({ tr, line, into, below }) =>
    !line.code && tr.insert(into, node('mention', { id: `u${String(below(5))}` })),
  ({ tr, line, into }) => line.size > 0 && tr.split(into),
  ({ tr, line, below }) =>
    tr.setBlockType(line.at, line.at, node('heading', null).type, { level: 1 + below(3) }),
];

/** The steps of one edit; none when it did not fit this document. */
export function randomEdit(doc: Node, random: () => number): readonly Step[] {
  const below = (n: number) => Math.floor(random() * n);
  const { tr } = EditorState.create({ schema, doc });
  const lines: Line[] = [];
  doc.descendants((n, pos) => {
    if (n.isTextblock)
      lines.push({ at: pos + 1, size: n.content.size, code: n.type.name === 'codeBlock' });
  });
  const gaps = [0];
  doc.forEach((n, offset) => gaps.push(offset + n.nodeSize));
  const line = lines[below(lines.length)] as Line;
  const from = line.at + below(line.size);
  const to = from + 1 + below(line.at + line.size - from);
  const into = line.at + below(line.size + 1);
  try {
    edits[below(edits.length)]?.({ tr, doc, random, below, gaps, line, into, from, to });
    tr.doc.check();
  } catch {
    return [];
  }
  return tr.steps.some((s, i) => cuts(tr.docs[i] as Node, s)) ? [] : tr.steps;
}

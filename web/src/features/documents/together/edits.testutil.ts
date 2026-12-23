// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Edits at random, by a seed: what people do to a document, for the tests
// of writing together.
import type { Node } from '@tiptap/pm/model';
import { EditorState } from '@tiptap/pm/state';
import type { Step } from '@tiptap/pm/transform';

import { documentSchema as schema } from '../editor/schema';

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

/** The steps of one edit; none when it did not fit this document. */
export function randomEdit(doc: Node, random: () => number): readonly Step[] {
  const below = (n: number) => Math.floor(random() * n);
  const pick = <T>(of: readonly T[]) => of[below(of.length)] as T;
  const { tr } = EditorState.create({ schema, doc });
  const lines: { at: number; size: number; code: boolean }[] = [];
  doc.descendants((n, pos) => {
    if (n.isTextblock)
      lines.push({ at: pos + 1, size: n.content.size, code: n.type.name === 'codeBlock' });
  });
  const gaps = [0];
  doc.forEach((n, offset) => gaps.push(offset + n.nodeSize));
  const line = pick(lines);
  const from = line.at + below(line.size);
  const to = from + 1 + below(line.at + line.size - from);
  const into = line.at + below(line.size + 1);
  try {
    switch (below(10)) {
      case 0:
      case 1:
      case 2:
        tr.insertText(pick(words), into);
        break;
      case 3:
        if (line.size > 1) tr.delete(from, to);
        break;
      case 4: {
        const mark = pick(marks(below(9)));
        if (line.size > 1 && !line.code) {
          if (random() < 0.7) tr.addMark(from, to, mark);
          else tr.removeMark(from, to, mark.type);
        }
        break;
      }
      case 5:
        tr.insert(pick(gaps), pick(blocks(pick(words))));
        break;
      case 6: {
        const i = below(doc.childCount);
        if (doc.childCount > 3) tr.delete(gaps[i] as number, gaps[i + 1] as number);
        break;
      }
      case 7:
        if (!line.code) tr.insert(into, node('mention', { id: `u${String(below(5))}` }));
        break;
      case 8:
        if (line.size > 0) tr.split(into);
        break;
      case 9:
        tr.setBlockType(line.at, line.at, node('heading', null).type, { level: 1 + below(3) });
    }
    tr.doc.check();
  } catch {
    return [];
  }
  return tr.steps.some((s, i) => cuts(tr.docs[i] as Node, s)) ? [] : tr.steps;
}

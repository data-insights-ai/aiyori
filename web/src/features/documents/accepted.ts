// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// What the server takes in a document beyond its schema (rules.go in
// internal/modules/documents/internal/engine), so nothing pasted makes it
// refuse the edit.
import { Fragment, Mark, type Node, Slice } from '@tiptap/pm/model';

import { slot } from '../slots';

export const mentioned = /^((group:)?[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}|channel|here)$/;
export const language = /^[A-Za-z0-9+#._-]{1,40}$/;
export const callouts = ['info', 'success', 'warning', 'danger'];
/** Whether a module brings the live block, and takes its parameters. */
const live = ({ kind, params }: Node['attrs']) =>
  typeof params === 'object' &&
  params !== null &&
  !Array.isArray(params) &&
  slot('liveBlocks').some((b) => b.kind === kind && b.accepts(params as Record<string, unknown>));

/** How many live blocks a document holds at most (liveblocks.go,
 * MaxLiveBlocks); a kind may set fewer. */
export const maxLiveBlocks = 40;

/** How many more live blocks of a kind the document takes. */
export function roomFor(doc: Node, kind: string): number {
  let all = 0;
  let same = 0;
  doc.descendants((n) => {
    if (n.type.name !== 'liveBlock') return;
    all += 1;
    if (n.attrs.kind === kind) same += 1;
  });
  const most = slot('liveBlocks').find((b) => b.kind === kind)?.most ?? maxLiveBlocks;
  return Math.min(maxLiveBlocks - all, most - same);
}
export const listTypes = ['1', 'a', 'A', 'i', 'I'];
export const aligns = ['left', 'center', 'right'];

/** How deep blocks nest at most (engine.go, MaxDepth). */
export const maxDepth = 32;

/** How deep the blocks of a node nest. */
export function depth(n: Node): number {
  let deepest = 0;
  n.forEach((child) => {
    if (child.isBlock) deepest = Math.max(deepest, 1 + depth(child));
  });
  return deepest;
}

/** The start of a numbered list as it is typed: a number the server takes
 * as its first; a longer one is text. */
export const numbered = /^(\d{1,9})\.\s$/;

/** Whether an address may be a link: http, https or mailto, with a host or
 * an address, without spaces and well escaped. */
export function safeHref(href: string): boolean {
  if (new TextEncoder().encode(href).length > 2048) return false;
  if (/[\u0000- \u007f]|%(?![0-9a-fA-F]{2})/.test(href)) return false;
  if (/^mailto:[^?/#]/i.test(href)) return true;
  const parts = /^https?:\/\/(?:([^/?#]*)@)?([^/?#@]+)/i.exec(href);
  // Go reads these more strictly than the browser: no escape and no such
  // sign in a host, plain letters in a user's name.
  if (!parts || /[%\\"`{}<>^|]/.test(parts[2] ?? '')) return false;
  return /^[\w.~!$&'()*+,;=:%-]*$/.test(parts[1] ?? '') && URL.canParse(href);
}

/** What no text on the server holds; a plain paste may bring it, as it may
 * bring half a character. */
const nul = '\u0000';

/** The marks that may stand together: code stands alone, and gives way to a
 * link, whose address is more than its look. */
function together(marks: readonly Mark[]): readonly Mark[] {
  const linked = marks.some((m) => m.type.name === 'link');
  const kept = linked ? marks.filter((m) => m.type.name !== 'code') : marks;
  return kept.reduce((set, m) => m.addToSet(set), Mark.none);
}

/** The highest number the server takes as a list's first. */
const lastStart = 1e9;

/** Whether the server takes the text as it is: how deep it nests, where
 * its links lead, which marks stand together, where its lists start, how
 * many live blocks it holds, and no NUL. */
export function takes(doc: Node): boolean {
  const strange: Node[] = [];
  const kinds = new Set<string>();
  doc.descendants((n) => {
    if (n.text?.includes(nul)) strange.push(n);
    if (n.marks.some((m) => m.type.name === 'link' && !safeHref(String(m.attrs.href))))
      strange.push(n);
    if (n.marks.length > 1 && !Mark.sameSet(n.marks, together(n.marks))) strange.push(n);
    if (n.type.name === 'orderedList' && whole(n.attrs.start, 0, lastStart, -1) === -1)
      strange.push(n);
    if (n.type.name === 'liveBlock') kinds.add(String(n.attrs.kind));
  });
  return (
    strange.length === 0 &&
    depth(doc) <= maxDepth &&
    [...kinds].every((kind) => roomFor(doc, kind) >= 0)
  );
}

const whole = (v: unknown, from: number, to: number, otherwise: number) =>
  Number.isInteger(v) && (v as number) >= from && (v as number) <= to ? v : otherwise;
const oneOf = (v: unknown, of: readonly string[], otherwise: string | null) =>
  of.includes(v as string) ? v : otherwise;

const cell = (a: Node['attrs']) => ({
  ...a,
  colspan: whole(a.colspan, 1, 100, 1),
  rowspan: whole(a.rowspan, 1, 1000, 1),
  colwidth: null,
  align: oneOf(a.align, aligns, null),
});

/** The attributes a block keeps; what the server would refuse falls back. */
const attributes: Record<string, (a: Node['attrs']) => Node['attrs']> = {
  codeBlock: (a) => ({
    ...a,
    language: typeof a.language === 'string' && language.test(a.language) ? a.language : null,
  }),
  orderedList: (a) => ({
    start: whole(a.start, 0, lastStart, 1),
    type: oneOf(a.type, listTypes, null),
  }),
  callout: (a) => ({ kind: oneOf(a.kind, callouts, 'info') }),
  tableCell: cell,
  tableHeader: cell,
};

/** A link keeps its address alone: its title, class and target are not
 * the writer's. */
function acceptedMarks(marks: readonly Mark[]): readonly Mark[] {
  const own = marks.flatMap((m) => {
    if (m.type.name !== 'link') return [m];
    const href = String(m.attrs.href);
    return safeHref(href) ? [m.type.create({ href })] : [];
  });
  return together(own);
}

function acceptedNodes(content: Fragment): Fragment {
  const out: Node[] = [];
  content.forEach((n) => {
    if (n.type.name === 'mention' && !mentioned.test(String(n.attrs.id))) return;
    if (n.type.name === 'liveBlock' && !live(n.attrs)) return;
    const marks = acceptedMarks(n.marks);
    if (n.isText) {
      const text = (n.text ?? '').replaceAll(nul, '').replace(/\p{Surrogate}/gu, '\ufffd');
      if (text) out.push(n.type.schema.text(text, marks));
      return;
    }
    const attrs = attributes[n.type.name]?.(n.attrs) ?? n.attrs;
    out.push(n.type.create(attrs, acceptedNodes(n.content), marks));
  });
  return Fragment.fromArray(out);
}

/** What is pasted, as the server takes it. */
export const acceptedSlice = (slice: Slice): Slice =>
  new Slice(acceptedNodes(slice.content), slice.openStart, slice.openEnd);

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Node } from '@tiptap/pm/model';
import { type EditorState, Plugin, PluginKey, type Transaction } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';

import { standingOf, toScreen } from '../together';
import type { DocumentEdit, DocumentEditChange, DocumentEditList } from './queries';

/** A place between two blocks where the text says something of an edit:
 * a change it suggests, or that it wrote the blocks above. */
export interface Spot {
  key: string;
  edit: DocumentEdit;
  /** The change suggested here; undefined below what is in effect. */
  change?: DocumentEditChange;
  /** Whether it is the edit's first, which is where it is decided. */
  first: boolean;
  /** Where its part of the page goes. */
  dom: HTMLElement;
}

interface Marks {
  /** Edits at a version this browser has not reached. */
  waiting?: DocumentEditList | undefined;
  /** The blocks written, and those a suggestion takes away. */
  blocks: DecorationSet;
  spots: readonly Spot[];
  at: ReadonlyMap<string, number>;
}

const key = new PluginKey<Marks>('automation');
const nothing: Marks = { blocks: DecorationSet.empty, spots: [], at: new Map() };

/** Shows the edits as the server lists them. */
export const showEdits = (state: EditorState, waiting: DocumentEditList) =>
  state.tr.setMeta(key, waiting).setMeta('addToHistory', false);

export const spotsOf = (state: EditorState) => (key.getState(state) ?? nothing).spots;

interface Marked {
  from: number;
  to: number;
  className: string;
  /** The edit that wrote it. */
  writtenBy?: string;
}

const byAutomation = (spec: { writtenBy?: string }) => spec.writtenBy !== undefined;

/** A mark on each block of the text that lies in one of the ranges. */
function onBlocks(doc: Node, ranges: readonly Marked[]): DecorationSet {
  const marks: Decoration[] = [];
  if (ranges.length > 0)
    doc.forEach((node, from) => {
      const to = from + node.nodeSize;
      for (const { className, writtenBy, ...r } of ranges)
        if (r.from <= from && to <= r.to)
          marks.push(Decoration.node(from, to, { class: className }, { writtenBy }));
    });
  return DecorationSet.create(doc, marks);
}

/** Places the edits of the version this browser has now. */
function placed(before: Marks, listed: DocumentEditList, state: EditorState): Marks {
  const doms = new Map(before.spots.map((s) => [s.key, s.dom]));
  const spots: Spot[] = [];
  const at = new Map<string, number>();
  const ranges: Marked[] = [];
  const onScreen = (r: { from: number; to: number }) => ({
    from: toScreen(state, Math.max(0, r.from), 1),
    to: toScreen(state, Math.max(0, r.to), -1),
  });
  const spot = (s: Omit<Spot, 'dom'>, pos: number) => {
    // The element stays, and with it what the person does there.
    spots.push({ ...s, dom: doms.get(s.key) ?? document.createElement('div') });
    at.set(s.key, pos);
  };
  for (const edit of listed.items) {
    edit.changes.forEach((change, i) => {
      const r = onScreen(change.range);
      if (change.before !== undefined) ranges.push({ ...r, className: 'edit-replaced' });
      spot(
        { key: `${edit.id}:${String(i)}`, edit, change, first: i === 0 },
        Math.max(r.from, r.to),
      );
    });
    const written = edit.written.map(onScreen);
    for (const r of written) ranges.push({ ...r, className: 'edit-written', writtenBy: edit.id });
    const last = written.at(-1);
    if (last) spot({ key: edit.id, edit, first: true }, last.to);
  }
  return { blocks: onBlocks(state.doc, ranges), spots, at };
}

/** Follows an edit of the text; a block someone writes in is no longer
 * automation's. */
function moved(marks: Marks, tr: Transaction): Marks {
  if (marks.spots.length === 0) return marks;
  let blocks = marks.blocks.map(tr.mapping, tr.doc);
  tr.mapping.maps.forEach((map, i) => {
    const since = tr.mapping.slice(i + 1);
    map.forEach((_from, _to, from, to) => {
      const start = since.map(from, -1);
      const end = since.map(to, 1);
      const touched = blocks.find(start, end, byAutomation);
      blocks = blocks.remove(touched.filter((d) => d.from < end && start < d.to));
    });
  });
  const still = new Set(
    blocks
      .find(undefined, undefined, byAutomation)
      .map((d) => (d.spec as { writtenBy: string }).writtenBy),
  );
  const spots = marks.spots.filter((s) => s.change !== undefined || still.has(s.edit.id));
  const at = new Map(spots.map((s) => [s.key, tr.mapping.map(marks.at.get(s.key) ?? 0, -1)]));
  // The same list while none went, which is what the page renders by.
  return {
    ...marks,
    blocks,
    at,
    spots: spots.length === marks.spots.length ? marks.spots : spots,
  };
}

/** Marks what automation wrote and suggests; it stands after the plugin
 * `together`. The page fills each spot's element (EditsInText). */
export function editMarks(): Plugin<Marks> {
  return new Plugin<Marks>({
    key,
    state: {
      init: () => nothing,
      apply(tr, before, _old, state) {
        const waiting = (tr.getMeta(key) as DocumentEditList | undefined) ?? before.waiting;
        if (waiting && waiting.version === standingOf(state).version)
          return placed(before, waiting, state);
        const marks = tr.docChanged ? moved(before, tr) : before;
        return marks.waiting === waiting ? marks : { ...marks, waiting };
      },
    },
    props: {
      decorations(state) {
        const { blocks, spots, at } = key.getState(state) ?? nothing;
        return blocks.add(
          state.doc,
          spots.map((s) =>
            Decoration.widget(at.get(s.key) ?? 0, s.dom, {
              key: s.key,
              side: -1,
              ignoreSelection: true,
              // What happens in it is the page's, not the text's.
              stopEvent: () => true,
            }),
          ),
        );
      },
    },
  });
}

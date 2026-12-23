// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type EditorState, Plugin, PluginKey, type Transaction } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';

import type { DocumentCommentList } from './queries';
import { standingOf, toConfirmed, toScreen } from '../together';
import { wordsBetween } from '../schema';

interface Range {
  from: number;
  to: number;
}

interface Marks {
  /** The words of each comment, by its message, as they are on screen. */
  shown: ReadonlyMap<string, Range>;
  /** Comments at a version this browser has not reached. */
  waiting?: DocumentCommentList | undefined;
  /** The words a comment is being written on. */
  asked?: Range | undefined;
  /** The comment the reader looks at. */
  current?: string | undefined;
}

type News = Partial<Pick<Marks, 'waiting' | 'asked' | 'current'>>;

const key = new PluginKey<Marks>('comments');
const nothing: Marks = { shown: new Map() };
const marksOf = (state: EditorState) => key.getState(state) ?? nothing;

const tell = (state: EditorState, news: News) =>
  state.tr.setMeta(key, news).setMeta('addToHistory', false);

/** Shows the comments as the server lists them. */
export const showComments = (state: EditorState, waiting: DocumentCommentList) =>
  tell(state, { waiting });

/** Points out one comment, or none. */
export const pointOut = (state: EditorState, current: string | undefined) =>
  tell(state, { current });

/** Marks the selection, or without one the block of the caret, as what a
 * comment is about; undefined takes the mark away. */
export function askComment(state: EditorState, ask: boolean): Transaction {
  const { from, to, empty, $from } = state.selection;
  if (!ask) return tell(state, { asked: undefined });
  return tell(state, { asked: empty ? { from: $from.start(), to: $from.end() } : { from, to } });
}

/** What a comment is being written on, with its words. */
export function asked(state: EditorState): { words: string } | undefined {
  const range = marksOf(state).asked;
  if (!range) return undefined;
  const words = wordsBetween(state.doc, range.from, range.to);
  return words === '' ? undefined : { words };
}

/** The same range as the server knows it; undefined while the words are
 * not saved yet. */
export function askedOfServer(state: EditorState): { version: number; range: Range } | undefined {
  const range = marksOf(state).asked;
  if (!range) return undefined;
  const from = toConfirmed(state, range.from, 1);
  const to = toConfirmed(state, range.to, -1);
  return from < to ? { version: standingOf(state).version, range: { from, to } } : undefined;
}

/** Follows an edit by the server's rule: what is typed at an edge stays
 * outside, and deleted words do not come back. */
function moved(marks: Marks, tr: Transaction): Marks {
  if (!tr.docChanged) return marks;
  const over = ({ from, to }: Range): Range | undefined => {
    const r = { from: tr.mapping.map(from, 1), to: tr.mapping.map(to, -1) };
    return r.from < r.to ? r : undefined;
  };
  const shown = new Map<string, Range>();
  for (const [id, r] of marks.shown) {
    const now = over(r);
    if (now) shown.set(id, now);
  }
  return { ...marks, shown, asked: marks.asked && over(marks.asked) };
}

/** Places the comments of the version this browser has now. */
function reached(marks: Marks, state: EditorState): Marks {
  const { waiting } = marks;
  if (waiting?.version !== standingOf(state).version) return marks;
  const shown = new Map<string, Range>();
  for (const { messageId, range } of waiting.items) {
    if (!range) continue;
    const r = { from: toScreen(state, range.from, 1), to: toScreen(state, range.to, -1) };
    if (r.from < r.to) shown.set(messageId, r);
  }
  return { ...marks, shown, waiting: undefined };
}

/** Marks the words that have comments; it stands after the plugin
 * `together`. A click on them opens the comment. */
export function commentMarks(onOpen: (messageId: string) => void): Plugin<Marks> {
  return new Plugin<Marks>({
    key,
    state: {
      init: () => nothing,
      apply(tr, before, _old, state) {
        const news = tr.getMeta(key) as News | undefined;
        return reached({ ...moved(before, tr), ...news }, state);
      },
    },
    props: {
      decorations(state) {
        const { shown, asked: at, current } = marksOf(state);
        const marks = [...shown].map(([id, r]) =>
          Decoration.inline(r.from, r.to, {
            class: id === current ? 'commented is-current' : 'commented',
            'data-comment': id,
          }),
        );
        if (at) marks.push(Decoration.inline(at.from, at.to, { class: 'commented is-current' }));
        return DecorationSet.create(state.doc, marks);
      },
      handleClick(view, _pos, event) {
        const on = (event.target as HTMLElement | null)?.closest<HTMLElement>('[data-comment]');
        const id = on?.dataset.comment;
        // Selecting text, or following a link, is not opening a comment.
        if (id !== undefined && view.state.selection.empty && !event.metaKey && !event.ctrlKey)
          onOpen(id);
        return false;
      },
    },
  });
}

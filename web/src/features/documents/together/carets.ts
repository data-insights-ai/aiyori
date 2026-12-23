// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type EditorState, Plugin, PluginKey, type Transaction } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';

import type { RealtimeEvent } from '../../../realtime/contract';
import { fromServer, standingOf, toScreen } from './state';

/** A person's selection, as positions on the screen. */
interface Caret {
  anchor: number;
  head: number;
}

/** One told of a version this browser has not reached waits for it. */
interface Told extends Caret {
  version: number;
}

interface Carets {
  shown: ReadonlyMap<string, Caret>;
  waiting: ReadonlyMap<string, Told>;
}

type News = { userId: string; told?: Told | undefined };

const key = new PluginKey<Carets>('carets');

/** How many colours the carets have (document.css). */
const colours = 6;

/** A person's colour, the same in every browser. */
export function colourOf(userId: string): number {
  let sum = 0;
  for (const c of userId) sum = (sum * 31 + c.charCodeAt(0)) >>> 0;
  return (sum % colours) + 1;
}

/** The people whose caret shows, who are in the document now. */
export const peopleIn = (state: EditorState): string[] => [
  ...(key.getState(state)?.shown.keys() ?? []),
];

/** What a document.caret event says to this editor. */
export function caretNews(state: EditorState, event: RealtimeEvent): Transaction | undefined {
  const { userId, version, anchor, head } = event;
  if (!userId) return undefined;
  const told =
    version === undefined || anchor === undefined || head === undefined
      ? undefined
      : { version, anchor, head };
  return caretOf(state, { userId, told });
}

/** The person left, or was not heard of for long. */
export const caretLeft = (state: EditorState, userId: string) => caretOf(state, { userId });

const caretOf = (state: EditorState, news: News) =>
  state.tr.setMeta(key, news).setMeta('addToHistory', false);

/** Follows an edit: a caret stays behind what its person typed, which
 * comes from the server, and before what this one types right at it. */
function moved(carets: Carets, tr: Transaction): Carets {
  if (!tr.docChanged) return carets;
  const shown = new Map<string, Caret>();
  const side = fromServer(tr) ? 1 : -1;
  const at = (pos: number) => tr.mapping.map(pos, side);
  for (const [id, c] of carets.shown) shown.set(id, { anchor: at(c.anchor), head: at(c.head) });
  return { ...carets, shown };
}

function told(carets: Carets, { userId, told: news }: News): Carets {
  const shown = new Map(carets.shown);
  const waiting = new Map(carets.waiting);
  waiting.delete(userId);
  if (news) waiting.set(userId, news);
  else shown.delete(userId);
  return { shown, waiting };
}

/** Shows those whose version is reached. One of an older version is left:
 * the caret that shows was moved along since, and the next word of its
 * person tells anew. */
function reached(carets: Carets, state: EditorState): Carets {
  const { version } = standingOf(state);
  if (![...carets.waiting.values()].some((c) => c.version <= version)) return carets;
  const shown = new Map(carets.shown);
  const waiting = new Map<string, Told>();
  for (const [id, c] of carets.waiting) {
    if (c.version > version) waiting.set(id, c);
    else if (c.version === version || !shown.has(id))
      shown.set(id, { anchor: toScreen(state, c.anchor), head: toScreen(state, c.head) });
  }
  return { shown, waiting };
}

/** Draws where the others are; it stands after the plugin `together`. */
export function carets(nameOf: (userId: string) => string): Plugin<Carets> {
  return new Plugin<Carets>({
    key,
    state: {
      init: () => ({ shown: new Map(), waiting: new Map() }),
      apply(tr, before, _old, state) {
        const news = tr.getMeta(key) as News | undefined;
        const now = moved(before, tr);
        return reached(news ? told(now, news) : now, state);
      },
    },
    props: {
      decorations(state) {
        const { shown } = key.getState(state) ?? { shown: new Map<string, Caret>() };
        const size = state.doc.content.size;
        const within = (pos: number) => Math.max(0, Math.min(pos, size));
        const marks = [...shown].flatMap(([id, c]) => {
          const [anchor, head] = [within(c.anchor), within(c.head)];
          const colour = `caret-${String(colourOf(id))}`;
          const widget = Decoration.widget(head, () => mark(nameOf(id), colour), {
            key: `${id}:${nameOf(id)}`,
            side: 10,
            ignoreSelection: true,
          });
          if (anchor === head) return [widget];
          const [from, to] = [Math.min(anchor, head), Math.max(anchor, head)];
          return [Decoration.inline(from, to, { class: `caret-range ${colour}` }), widget];
        });
        return DecorationSet.create(state.doc, marks);
      },
    },
  });
}

/** The caret with its person's name; the page's list of who is there says
 * it to assistive technology. */
function mark(name: string, colour: string): HTMLElement {
  const caret = document.createElement('span');
  caret.className = `caret ${colour}`;
  caret.setAttribute('aria-hidden', 'true');
  const label = document.createElement('span');
  label.className = 'caret-name';
  label.textContent = name;
  caret.append(label);
  return caret;
}

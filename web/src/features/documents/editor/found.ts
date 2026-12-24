// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import type { Node } from '@tiptap/pm/model';
import { Plugin, PluginKey, TextSelection } from '@tiptap/pm/state';
import { Decoration, DecorationSet } from '@tiptap/pm/view';
import { useEditorState } from '@tiptap/react';
import { useEffect, useRef } from 'react';

import { useTouchLayout } from '../../../ui/media';

interface Range {
  from: number;
  to: number;
}

const key = new PluginKey<Range | null>('found');

/** A block of text by its place among them, from 0, as the server's search
 * counts them (Texts in internal/modules/documents/internal/engine). */
function blockAt(doc: Node, place: number): Range | null {
  let left = place;
  let found: Range | null = null;
  doc.descendants((node, pos) => {
    if (found || !node.isTextblock) return !found;
    if (left === 0) found = { from: pos, to: pos + node.nodeSize };
    left -= 1;
    return false;
  });
  return found;
}

/** Points out the block a search result opened. */
export const foundBlock = () =>
  new Plugin<Range | null>({
    key,
    state: {
      init: () => null,
      apply(tr, before) {
        const news = tr.getMeta(key) as { found: Range | null } | undefined;
        if (news) return news.found;
        if (!before || !tr.docChanged) return before;
        const { pos: from, deleted } = tr.mapping.mapResult(before.from, 1);
        const node = deleted ? null : tr.doc.nodeAt(from);
        return node?.isTextblock ? { from, to: from + node.nodeSize } : null;
      },
    },
    props: {
      decorations(state) {
        const at = key.getState(state);
        return at
          ? DecorationSet.create(state.doc, [
              Decoration.node(at.from, at.to, { class: 'is-found' }),
            ])
          : null;
      },
    },
  });

/** Brings the block a search result leads to into view and puts the focus
 * there, with the caret at its start where the reader writes, so a screen
 * reader reads on from it. On a touch screen the focus stays where it is:
 * it would open the keyboard over the text. The text may have changed since the search:
 * without a block there it opens at its start. Answers whether it is there. */
export function useFoundBlock(editor: Editor, place: number | undefined): boolean {
  const touch = useTouchLayout();
  const focuses = useRef(!touch);
  useEffect(() => {
    focuses.current = !touch;
  }, [touch]);
  useEffect(() => {
    if (editor.isDestroyed) return;
    const found = place === undefined ? null : blockAt(editor.state.doc, place);
    const tr = editor.state.tr.setMeta(key, { found }).setMeta('addToHistory', false);
    if (found && focuses.current)
      tr.setSelection(TextSelection.near(tr.doc.resolve(found.from + 1)));
    editor.view.dispatch(tr);
    if (!found) return;
    if (focuses.current) editor.view.dom.focus({ preventScroll: true });
    editor.view.dom.querySelector('.is-found')?.scrollIntoView({ block: 'center' });
  }, [editor, place]);
  return useEditorState({ editor, selector: ({ editor: e }) => key.getState(e.state) != null });
}

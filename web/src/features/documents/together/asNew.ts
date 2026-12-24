// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fragment, type Node, Slice } from '@tiptap/pm/model';
import { ReplaceStep } from '@tiptap/pm/transform';

import { DocumentMention, emptyDocument } from '../schema';
import { takeShelf } from './shelf';
import { type Kept, maxBytes, sizeOf } from './state';

/** A text as unsent edits of a new, empty document: its blocks, as many in
 * a step as one commit takes. */
export function asNew(text: Node): Kept {
  const empty = text.type.schema.nodeFromJSON(emptyDocument);
  const steps: Kept['steps'] = [];
  let blocks: Node[] = [];
  let size = 0;
  let end = 0;
  const put = () => {
    // The first ones take the place of the empty paragraph.
    const upTo = steps.length === 0 ? empty.content.size : end;
    const added = Fragment.from(blocks);
    steps.push({ step: new ReplaceStep(end, upTo, new Slice(added, 0, 0)).toJSON() as unknown });
    end += added.size;
    blocks = [];
    size = 0;
  };
  text.forEach((block) => {
    const more = sizeOf(block);
    if (blocks.length > 0 && size + more > maxBytes / 2) put();
    blocks.push(block);
    size += more;
  });
  put();
  return { version: 0, confirmed: emptyDocument, steps };
}

/** The name of whom a mention is of; undefined for a deleted account or
 * group, whose mention stays one: it notifies nobody. */
export type NameOf = (id: string) => string | undefined;

/** The nodes with each mention as a name: those the text mentions heard of
 * it from the document it is a copy of. */
export const asNames = (nodes: Fragment, nameOf: NameOf): Fragment =>
  Fragment.fromArray(
    nodes.content.map((node) => {
      if (node.type.name !== DocumentMention.name) return node.copy(asNames(node.content, nameOf));
      const name = nameOf(String(node.attrs.id));
      return name === undefined ? node : node.type.schema.text(`@${name}`, node.marks);
    }),
  );

/** The ids a text mentions, each once. */
export function mentionedIn(text: Node): string[] {
  const ids = new Set<string>();
  text.descendants((node) => {
    if (node.type.name === DocumentMention.name) ids.add(String(node.attrs.id));
  });
  return [...ids];
}

/** Lays a text on this device's shelf of a new document, whose page then
 * sends it as it sends every edit kept here: also after a reload, or once
 * the server can be reached again. It mentions nobody anew (asNames).
 * False when this device has no room. */
export async function bringTo(
  person: string,
  documentId: string,
  text: Node,
  nameOf: NameOf,
): Promise<boolean> {
  const open = new AbortController();
  try {
    const shelf = await takeShelf(person, documentId, open.signal);
    shelf.put(asNew(text.copy(asNames(text.content, nameOf))));
    return shelf.lasting();
  } finally {
    open.abort();
  }
}

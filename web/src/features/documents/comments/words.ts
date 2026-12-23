// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Node } from '@tiptap/pm/model';

/** The words between two positions as the server quotes them: a space
 * between blocks, a mention as its token. */
export const wordsBetween = (doc: Node, from: number, to: number): string =>
  doc
    .textBetween(from, to, ' ', (leaf) =>
      leaf.type.name === 'mention' ? `<@${String(leaf.attrs.id)}>` : ' ',
    )
    .trim();

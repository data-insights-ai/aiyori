// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { MdNode } from './textTokens';

/** HTML in a message's Markdown as the text it is. CommonMark reads
 * `<name>` or `a <b> c` as HTML; the renderer must never make elements of
 * it, and dropping it hid what people wrote (a line starting with a tag
 * hid its whole block). React escapes the text, so nothing runs. It runs after
 * the mentions: the server counts no mention in HTML (mentions/tokens.go),
 * so none shows as one. */
export function remarkHtmlText() {
  return (tree: MdNode) => {
    asText(tree, true);
  };
}

function asText(node: MdNode, blocks: boolean) {
  if (!node.children) return;
  node.children = node.children.map((child) => {
    if (child.type !== 'html') {
      // A block's children are blocks only in the root, a quote and a list item.
      asText(child, ['blockquote', 'listItem', 'footnoteDefinition'].includes(child.type));
      return child;
    }
    // An HTML block (<pre>, a comment) runs across blank lines, so the empty
    // paragraphs withEmptyLines put there (lines.ts) are its own again.
    const value = (child.value ?? '').replace(/^&nbsp;$/gm, '');
    const text: MdNode = { type: 'text', value };
    return blocks ? { type: 'paragraph', children: [text] } : text;
  });
}

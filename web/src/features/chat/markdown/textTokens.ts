// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/** An mdast node, as far as the remark plugins of a message need it. */
export interface MdNode {
  type: string;
  value?: string;
  children?: MdNode[];
  position?: { start: { offset?: number }; end: { offset?: number } };
  data?: { hName: string; hProperties: Record<string, string> };
}

/** Splits a text at the matches of pattern (global) that `element` turns
 * into a node, in their order; a match it leaves undefined stays text. */
export function splitText(
  text: string,
  pattern: RegExp,
  element: (match: RegExpExecArray) => MdNode | undefined,
): MdNode[] {
  const out: MdNode[] = [];
  let last = 0;
  for (const match of text.matchAll(pattern)) {
    const node = element(match);
    if (node === undefined) continue;
    if (match.index > last) out.push({ type: 'text', value: text.slice(last, match.index) });
    out.push(node);
    last = match.index + match[0].length;
  }
  if (last < text.length) out.push({ type: 'text', value: text.slice(last) });
  return out;
}

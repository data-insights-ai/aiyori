// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type MdNode, splitText } from './textTokens';

/**
 * A message's lines, as a chat shows them. Blocks follow CommonMark: the
 * first blank line between two blocks is the break between them, which a
 * message shows as a gap of one line (styles.css, `.msg .md`). Each
 * further blank line is an empty line, up to maxEmptyLines in a row, as
 * in Slack; CommonMark alone would read any number of blank lines as one
 * break. A line break inside a paragraph is a new line, not CommonMark's
 * space (remarkLineBreaks). The composer writes a text by this rule
 * (messageMarkdown.ts), the renderer and the editor read it by the same
 * one (withEmptyLines), and api/core.yaml documents it for every other
 * writer. Blank lines in a fenced code block are code.
 */
export const maxEmptyLines = 2;

// A fence may stand in a quote or a list item, behind their marks and
// any indent; blank lines in it are code there too.
const container = String.raw`^[ \t]*(?:(?:>|[-*+][ \t]|\d{1,9}[.)][ \t])[ \t]*)*`;
const fenceOpen = new RegExp(`${container}(\`{3,}|~{3,})`);
const fenceClose = new RegExp(`${container}(\`{3,}|~{3,})\\s*$`);

/** The text with each run of blank lines outside code replaced by the
 * lines `gap` makes of the empty lines it stands for; blank lines at the
 * start and the end go. */
function mapGaps(text: string, gap: (empty: number) => string[]): string {
  const out: string[] = [];
  let fence: string | undefined;
  let blanks = 0;
  for (const line of text.split('\n')) {
    if (fence !== undefined) {
      out.push(line);
      if (closes(line, fence)) fence = undefined;
      continue;
    }
    if (line.trim() === '') {
      blanks++;
      continue;
    }
    if (blanks > 0 && out.length > 0) out.push(...gap(Math.min(maxEmptyLines, blanks - 1)));
    blanks = 0;
    out.push(line);
    fence = fenceOpen.exec(line)?.[1];
  }
  return out.join('\n');
}

function closes(line: string, fence: string): boolean {
  const close = fenceClose.exec(line)?.[1];
  return close !== undefined && close[0] === fence[0] && close.length >= fence.length;
}

/** The text as a message keeps it: no blank lines at its start or end,
 * and at most maxEmptyLines empty lines after a block break. */
export function messageLines(text: string): string {
  return mapGaps(text, (empty) => Array<string>(empty + 1).fill(''));
}

/** The text with each empty line as an empty paragraph (`&nbsp;`), which
 * CommonMark keeps and the editor reads as one. */
export function withEmptyLines(text: string): string {
  return mapGaps(text, (empty) => ['', ...Array<string>(empty).fill('&nbsp;\n')]);
}

/** A remark plugin: a line break in a paragraph is a new line (`<br>`),
 * as the person wrote it, not a space. */
export function remarkLineBreaks() {
  return (tree: MdNode) => {
    breakLines(tree);
  };
}

function breakLines(node: MdNode) {
  if (!node.children) return;
  node.children = node.children.flatMap((child) => {
    if (child.type === 'text' && child.value?.includes('\n'))
      return splitText(child.value, /\n/g, () => ({ type: 'break' }));
    breakLines(child);
    return [child];
  });
}

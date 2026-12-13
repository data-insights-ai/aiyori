// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

// A table drawn in a terminal (Claude Code, psql, a CLI's output) arrives
// as plain text: box-drawing or ASCII borders around cells whose text wraps
// over several lines. Pasted into a message it becomes a Markdown table.

/** The lines that part cells: light, heavy, double, dashed and ASCII. */
const verticals = new Set(['│', '┃', '║', '╎', '╏', '┆', '┇', '┊', '┋', '|']);
/** The lines a rule is drawn with. */
const horizontals = new Set(['─', '━', '═', '╌', '╍', '┄', '┅', '┈', '┉', '-', '=', ':']);

const isBox = (c: string) => c >= '─' && c <= '╿';

type Line =
  | { kind: 'rule'; ascii: boolean; junctions: number }
  | { kind: 'cells'; ascii: boolean; cells: string[] };

/** A line's characters as one reads them: an emoji or a letter with its
 * accents is one, whatever its code units. */
const segmenter = new Intl.Segmenter();
const charsOf = (line: string) => Array.from(segmenter.segment(line), (s) => s.segment);

/** A rule (`┌──┬──┐`, `├──┼──┤`, `+--+--+`) with the junctions inside
 * it, or a row's line (`│ a │ b │`, `| a | b |`) with its cells, or
 * undefined for any other line. */
function lineOf(raw: string): Line | undefined {
  const chars = charsOf(raw.trim());
  if (chars.length < 2) return undefined;
  const ascii = chars[0] === '+' || chars[0] === '|';
  return ruleOf(chars, ascii) ?? cellsOf(chars, ascii);
}

function ruleOf(chars: string[], ascii: boolean): Line | undefined {
  const [first = '', last = ''] = [chars[0], chars.at(-1)];
  const inner = chars.slice(1, -1);
  const corner = (c: string) => (ascii ? c === '+' || c === '|' : isBox(c) && !horizontals.has(c));
  const drawn = (c: string) => (ascii ? /[-=:+|]/.test(c) : isBox(c));
  if (!corner(first) || !corner(last) || (ascii && !inner.includes('+'))) return undefined;
  if (!inner.some((c) => horizontals.has(c)) || !inner.every(drawn)) return undefined;
  return { kind: 'rule', ascii, junctions: inner.filter((c) => !horizontals.has(c)).length };
}

/** A row's line: framed by the lines that part its cells, `|` in ASCII and
 * a box-drawing one otherwise. */
function cellsOf(chars: string[], ascii: boolean): Line | undefined {
  const parts = (c: string | undefined) =>
    c !== undefined && verticals.has(c) && (c === '|') === ascii;
  if (!parts(chars[0]) || !parts(chars.at(-1))) return undefined;
  const cells: string[] = [];
  let cell = '';
  for (const c of chars.slice(1, -1)) {
    if (parts(c)) {
      cells.push(cell);
      cell = '';
    } else cell += c;
  }
  cells.push(cell);
  return { kind: 'cells', ascii, cells };
}

/** A cell's text as one Markdown cell: its lines joined by a space, its
 * spaces collapsed, a pipe escaped together with the backslashes before
 * it, so `C:\dir\|x` stays that text and does not end the cell. */
const cellText = (parts: string[]) =>
  parts
    .join(' ')
    .replace(/\s+/g, ' ')
    .trim()
    // Each run of backslashes is read once: before a pipe it is doubled and
    // the pipe escaped; a pipe alone is escaped.
    .replace(/\\+\|?|\|/g, (m) => (m.endsWith('|') ? `${m.slice(0, -1).repeat(2)}\\|` : m));

/** A row's lines, each a list of its cells' texts. */
type Row = string[][];

/** The blocks of row lines between the rules, or undefined when a line is
 * of another kind of border or other columns than the top rule's. */
function blocksOf(lines: Line[], top: Line & { kind: 'rule' }): Row[] | undefined {
  const blocks: Row[] = [];
  let block: Row | undefined;
  for (const line of lines) {
    const columns = line.kind === 'rule' ? line.junctions + 1 : line.cells.length;
    if (line.ascii !== top.ascii || columns !== top.junctions + 1) return undefined;
    if (line.kind === 'rule') block = undefined;
    else if (block) block.push(line.cells);
    else blocks.push((block = [line.cells]));
  }
  return blocks;
}

/** The header and the rows of a table's blocks. Without a rule under the
 * header, its first line is the header and each further line a row. A
 * box-drawn table (Claude Code) wraps a row's cells over the lines
 * between two rules; ASCII output with one block under the header (psql,
 * MySQL) has a row on each line. */
function rowsOf(blocks: Row[], ascii: boolean): [Row, Row[]] | undefined {
  const [head, ...body] = blocks;
  if (!head) return undefined;
  const single = (l: string[]): Row => [l];
  if (body.length === 0) return [head.slice(0, 1), head.slice(1).map(single)];
  if (ascii && body.length === 1) return [head, (body[0] ?? []).map(single)];
  return [head, body];
}

/**
 * The Markdown table of a drawn table, or undefined when its lines are not
 * one unambiguous table: it opens with a rule, every rule and row has the
 * same columns, at least two, and it has a row below its header.
 */
function tableOf(lines: Line[]): string | undefined {
  const top = lines[0];
  // One column is a framed text (a banner, a note), not a table.
  if (top?.kind !== 'rule' || top.junctions < 1) return undefined;
  const blocks = blocksOf(lines, top);
  const [header, rows] = (blocks && rowsOf(blocks, top.ascii)) ?? [[], []];
  if (rows.length === 0) return undefined;
  const columns = top.junctions + 1;
  const row = (r: Row) =>
    `| ${Array.from({ length: columns }, (_, i) => cellText(r.map((l) => l[i] ?? ''))).join(' | ')} |`;
  return [
    row(header),
    `| ${Array<string>(columns).fill('---').join(' | ')} |`,
    ...rows.map(row),
  ].join('\n');
}

/** A code fence's opening (its character and length), or undefined. */
const fenceOf = (line: string) => /^ {0,3}(`{3,}|~{3,})/.exec(line)?.[1];

/** Whether a line closes the fence opened by `open`: the same character,
 * at least as many, and nothing after them. */
const closes = (line: string, open: string) =>
  new RegExp(`^ {0,3}${open[0] === '`' ? '`' : '~'}{${String(open.length)},}\\s*$`).test(line);

/** A table's line as Markdown would read it: one indented by four spaces
 * or a tab is code, and stays as it is. */
const tableLineOf = (raw: string) => (/^( {4}|\t)/.test(raw) ? undefined : lineOf(raw));

/** The fence a line leaves open: one it opens, none when it closes the
 * open one. */
const fenceAfter = (line: string, open: string | undefined) =>
  open === undefined ? fenceOf(line) : closes(line, open) ? undefined : open;

/** The table lines from `at` on, the first one given. */
function runOf(lines: string[], at: number, first: Line): Line[] {
  const run = [first];
  for (let line = tableLineOf(lines[at + 1] ?? ''); line;) {
    run.push(line);
    line = tableLineOf(lines[at + run.length] ?? '');
  }
  return run;
}

/**
 * The pasted text with each table drawn in box-drawing characters or ASCII
 * (`+--+`) as a Markdown table, and all else as it was: the text around a
 * table, a Markdown table, a code block, and lines that only look like a
 * table. A converted table stands apart from the text around it by a
 * blank line, as Markdown needs. Returns the text itself when it holds no
 * such table. Each line is read once or twice, so a long paste (a log, a
 * long Markdown table) does not hold up the page.
 */
export function markdownTables(text: string): string {
  const lines = text.split(/\r?\n/);
  const out: string[] = [];
  let fence: string | undefined;
  let found = false;
  let i = 0;
  while (i < lines.length) {
    const raw = lines[i] ?? '';
    const first = fence === undefined ? tableLineOf(raw) : undefined;
    if (first?.kind !== 'rule') {
      fence = fenceAfter(raw, fence);
      out.push(raw);
      i++;
      continue;
    }
    const run = runOf(lines, i, first);
    const table = tableOf(run);
    const next = lines[i + run.length] ?? '';
    if (table === undefined) out.push(...lines.slice(i, i + run.length));
    else {
      found = true;
      if ((out.at(-1) ?? '').trim() !== '') out.push('');
      out.push(table, ...(next.trim() === '' ? [] : ['']));
    }
    i += run.length;
  }
  return found ? out.join('\n') : text;
}

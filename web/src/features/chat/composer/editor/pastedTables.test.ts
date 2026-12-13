// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { markdownTables } from './pastedTables';

const claudeCode = [
  '┌────────────────────┬──────────────────────────────┐',
  '│       Commit       │        What it fixes         │',
  '├────────────────────┼──────────────────────────────┤',
  '│ 80bb7058c          │ A reading with no table of   │',
  '│ reader/ocsf        │ connections crashed.         │',
  '├────────────────────┼──────────────────────────────┤',
  '│ 416463666 service  │ The graph now lives on day   │',
  '│                    │  shards on disk.             │',
  '└────────────────────┴──────────────────────────────┘',
].join('\n');

const commits = [
  '| Commit | What it fixes |',
  '| --- | --- |',
  '| 80bb7058c reader/ocsf | A reading with no table of connections crashed. |',
  '| 416463666 service | The graph now lives on day shards on disk. |',
].join('\n');

test('a Claude Code table becomes a Markdown table, wrapped cells joined', () => {
  expect(markdownTables(claudeCode)).toBe(commits);
  // Indented as a terminal shows it, with Windows line ends.
  expect(markdownTables(claudeCode.replace(/^/gm, '  ').replace(/\n/g, '\r\n'))).toBe(commits);
});

test('heavy, double and rounded borders', () => {
  const ab = '| a | b |\n| --- | --- |\n| 1 | 2 |';
  expect(markdownTables('┏━━━┳━━━┓\n┃ a ┃ b ┃\n┣━━━╋━━━┫\n┃ 1 ┃ 2 ┃\n┗━━━┻━━━┛')).toBe(ab);
  expect(markdownTables('╔═══╦═══╗\n║ a ║ b ║\n╠═══╬═══╣\n║ 1 ║ 2 ║\n╚═══╩═══╝')).toBe(ab);
  expect(markdownTables('╭───┬───╮\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n╰───┴───╯')).toBe(ab);
  // A double rule under a light table's header.
  expect(markdownTables('┌───┬───┐\n│ a │ b │\n╞═══╪═══╡\n│ 1 │ 2 │\n└───┴───┘')).toBe(ab);
});

test('an ASCII table, each line a row when no rule parts them', () => {
  const ascii = [
    '+----+-------+',
    '| id | name  |',
    '+----+-------+',
    '|  1 | Ada   |',
    '|  2 | Grace |',
    '+----+-------+',
  ].join('\n');
  expect(markdownTables(ascii)).toBe('| id | name |\n| --- | --- |\n| 1 | Ada |\n| 2 | Grace |');
});

test('a table without a rule under its header takes its first line as the header', () => {
  expect(markdownTables('┌───┬───┐\n│ a │ b │\n│ 1 │ 2 │\n└───┴───┘')).toBe(
    '| a | b |\n| --- | --- |\n| 1 | 2 |',
  );
});

test('wide characters do not shift the columns', () => {
  const wide = [
    '┌──────┬────────┐',
    '│ 名前 │ 状態   │',
    '├──────┼────────┤',
    '│ 🚀🚀 │ 完了 ✅ │',
    '└──────┴────────┘',
  ].join('\n');
  expect(markdownTables(wide)).toBe('| 名前 | 状態 |\n| --- | --- |\n| 🚀🚀 | 完了 ✅ |');
});

test('an empty cell stays empty and a pipe in a cell is escaped', () => {
  expect(markdownTables('┌───┬─────┐\n│ a │ b   │\n├───┼─────┤\n│   │ x|y │\n└───┴─────┘')).toBe(
    '| a | b |\n| --- | --- |\n|  | x\\|y |',
  );
});

test('the text around tables stays, each table apart by a blank line', () => {
  const ab = '┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘';
  expect(markdownTables(`Before:\n${ab}\nbetween\n\n${ab}\nafter **this**`)).toBe(
    [
      'Before:',
      '',
      '| a | b |\n| --- | --- |\n| 1 | 2 |',
      '',
      'between',
      '',
      '| a | b |\n| --- | --- |\n| 1 | 2 |',
      '',
      'after **this**',
    ].join('\n'),
  );
});

test('what is not one unambiguous table is left as it is', () => {
  for (const text of [
    // A box character in prose.
    'pick a │ b or ─ c',
    '│ alone │',
    // A Markdown table.
    '| a | b |\n| --- | --- |\n| 1 | 2 |',
    // A framed note of one column.
    '┌───────┐\n│ Note  │\n└───────┘',
    // A header and no row.
    '┌───┬───┐\n│ a │ b │\n└───┴───┘',
    // Rows of differing columns (a merged cell).
    '┌───┬───┐\n│ a │ b │\n├───┴───┤\n│ wide  │\n└───────┘',
    // No top rule: a selection that starts inside the table.
    '│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘',
    // A table in a code block, also one fenced by a longer fence or by
    // tildes, which a shorter or other fence inside does not close.
    '```\n┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘\n```',
    '````\n```\n┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘\n````',
    '~~~\n```\n┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘\n~~~',
    // A table indented as code.
    '    ┌───┬───┐\n    │ a │ b │\n    ├───┼───┤\n    │ 1 │ 2 │\n    └───┴───┘',
    // A rule alone.
    '────────',
  ]) {
    expect(markdownTables(text)).toBe(text);
  }
});

test('a table after a closed code block is converted', () => {
  expect(
    markdownTables('```\ncode\n```\n┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ 1 │ 2 │\n└───┴───┘'),
  ).toBe('```\ncode\n```\n\n| a | b |\n| --- | --- |\n| 1 | 2 |');
});

test('one box-drawn row wrapped over several lines stays one row', () => {
  const wrapped = [
    '┌──────┬──────────────┐',
    '│ id   │ note         │',
    '├──────┼──────────────┤',
    '│ 1    │ a long sente │',
    '│      │ nce, wrapped │',
    '└──────┴──────────────┘',
  ].join('\n');
  expect(markdownTables(wrapped)).toBe(
    '| id | note |\n| --- | --- |\n| 1 | a long sente nce, wrapped |',
  );
});

test('a Windows path keeps its backslashes, and a pipe after them its cell', () => {
  const paths =
    '┌──────────┬────────────┐\n│ path     │ note       │\n├──────────┼────────────┤\n│ C:\\tmp\\  │ a\\|b       │\n└──────────┴────────────┘';
  expect(markdownTables(paths)).toBe('| path | note |\n| --- | --- |\n| C:\\tmp\\ | a\\\\\\|b |');
});

/** The processor time read takes in ms: on a machine busy with other
 * builds the wall clock counts their time too, this process's does not. */
function timed(read: () => void): number {
  const start = process.cpuUsage();
  read();
  const used = process.cpuUsage(start);
  return (used.user + used.system) / 1000;
}

// Sixteen times the input takes about 16 to 35 times as long when the work
// is linear and 120 times or more when even one step is quadratic; 64 lies
// between with room on both sides, which a fixed time limit has not. The
// two sizes take turns, and the fastest of seven turns of each is compared.
function linear(small: () => void, large: () => void) {
  let fastSmall = Infinity;
  let fastLarge = Infinity;
  for (let i = 0; i < 7; i++) {
    fastSmall = Math.min(fastSmall, timed(small));
    fastLarge = Math.min(fastLarge, timed(large));
  }
  expect(fastLarge).toBeLessThan(64 * Math.max(fastSmall, 1));
}

test('a long paste is read in linear time', () => {
  const lines = (n: number, line: (i: number) => string) =>
    Array.from({ length: n }, (_, i) => line(i)).join('\n');
  const markdown = (n: number) => lines(n, (i) => `| ${String(i)} | row |`);
  expect(markdownTables(markdown(20000))).toBe(markdown(20000));
  linear(
    () => markdownTables(markdown(1250)),
    () => markdownTables(markdown(20000)),
  );
  // Opens like a table, but its last line breaks the columns.
  const broken = (n: number) => `┌───┬───┐\n${lines(n, () => '│ a │ b │')}\n│ x │`;
  expect(markdownTables(broken(20000))).toBe(broken(20000));
  linear(
    () => markdownTables(broken(1250)),
    () => markdownTables(broken(20000)),
  );
});

test('a long run of backslashes in a cell is escaped in linear time', () => {
  const table = (n: number) =>
    `┌───┬───┐\n│ a │ b │\n├───┼───┤\n│ ${'\\'.repeat(n)} │ x │\n└───┴───┘`;
  expect(markdownTables(table(100_000))).toContain('\\'.repeat(100_000));
  linear(
    () => markdownTables(table(6_250)),
    () => markdownTables(table(100_000)),
  );
});

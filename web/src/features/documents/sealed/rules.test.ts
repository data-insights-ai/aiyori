// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The rules every device holds a sealed document to, beyond what
// document.test.ts sends through the chain: titles, a document past its
// bounds that shrinks, live blocks of whatever kind, and the same random
// edits the server's rules take for a plain document.
import { documentSchema as schema, emptyDocument } from '../schema';
import { replacing, towards } from '../steps';
import { randomEdit, seeded } from '../together/edits.testutil';
import { applied, isTitle, limits, shallow, sound } from './rules';
import { said } from './testing';

test('a title is one line, trimmed and bounded', () => {
  expect(['Plan', 'Größe 2', '👩‍👩‍👧'.repeat(10)].every(isTitle)).toBe(true);
  expect(['', ' Plan', 'a  b', 'a\nb', 'x'.repeat(limits.title + 1), 5].some(isTitle)).toBe(false);
});

test('a document past its bound may shrink, and not grow', () => {
  const large = said('', ...Array.from({ length: limits.blocks + 2 }, () => 'x')).doc;
  const to = (n: number) => {
    const step = replacing(large, said('', ...Array.from({ length: n }, () => 'x')).doc);
    return applied(schema, large, [step?.toJSON()]);
  };
  expect(to(limits.blocks + 1)?.doc.childCount).toBe(limits.blocks + 1);
  expect(to(limits.blocks + 3)).toBeUndefined();
});

test('a live block is held to its form, whatever modules are on', () => {
  const block = (attrs: object) =>
    schema.nodeFromJSON({ type: 'doc', content: [{ type: 'liveBlock', attrs }] });
  expect(sound(block({ kind: 'unheardOf', params: { a: [1] } }))).toBe(true);
  expect(sound(block({ kind: 'no kind', params: {} }))).toBe(false);
  expect(sound(block({ kind: 'poll', params: { a: 'x'.repeat(limits.params) } }))).toBe(false);
});

test('JSON deeper than a document nests is refused before it is read', () => {
  expect(shallow(JSON.stringify(emptyDocument))).toBe(true);
  expect(shallow(JSON.stringify({ text: '[[['.repeat(100) + '"' }))).toBe(true);
  expect(shallow('['.repeat(100_000))).toBe(false);
});

test('what people do to a document is taken', () => {
  const random = seeded(7);
  let doc = schema.nodeFromJSON(emptyDocument);
  for (let i = 0; i < 150; i++) {
    // The edits mention made-up names; a mention holds an id.
    const edit = JSON.stringify(randomEdit(doc, random).map((s) => s.toJSON() as unknown));
    const steps = JSON.parse(edit.replaceAll(/"u\d"/g, '"channel"')) as unknown[];
    const made = applied(schema, doc, steps);
    expect(made, JSON.stringify(steps)).toBeDefined();
    if (made) ({ doc } = made);
  }
});

test('a large table comes in steps that each leave whole rows, and what follows it stays', () => {
  const cell = (n: number) => ({
    type: 'tableCell',
    content: [{ type: 'paragraph', content: [{ type: 'text', text: `${String(n)} `.repeat(50) }] }],
  });
  const row = (_: unknown, n: number) => ({ type: 'tableRow', content: [cell(n), cell(n)] });
  const tail = { type: 'paragraph', content: [{ type: 'text', text: 'after' }] };
  const table = { type: 'table', content: Array.from({ length: 40 }, row) };
  const to = schema.nodeFromJSON({ type: 'doc', content: [table, tail] });
  let doc = schema.nodeFromJSON({ type: 'doc', content: [tail] });
  let steps = 0;
  for (; steps < 50; steps++) {
    const from = doc;
    const step = towards(from, to, 4000, (s) => applied(schema, from, s) !== undefined);
    if (!step) break;
    expect(JSON.stringify([step.toJSON()]).length).toBeLessThanOrEqual(4000);
    doc = step.apply(from).doc ?? from;
    expect(doc.lastChild?.textContent).toBe('after');
  }
  expect(doc.eq(to)).toBe(true);
  expect(steps).toBeGreaterThan(3);
});

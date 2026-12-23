// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ProblemError, Unreachable } from '../../../api/problem';
import { emptyDocument } from '../schema';
import { Server } from './testing';
import { sendLeft } from './left';
import { forgetDocument, takeShelf } from './shelf';
import type { Kept } from './state';

/** The browser's locks by their rule: one holder of a name, freed a
 * moment after the holder's work ends. */
function fakeLocks() {
  const held = new Set<string>();
  return {
    request: async (name: string, _: object, work: (lock: object | null) => Promise<void>) => {
      if (held.has(name)) return work(null);
      held.add(name);
      try {
        await work({});
        await Promise.resolve();
      } finally {
        held.delete(name);
      }
    },
  };
}

const kept = (version: number): Kept => ({ version, confirmed: emptyDocument, steps: [] });
const page = () => new AbortController();

test('a page gone before it had its shelf leaves it to the next one', async () => {
  vi.stubGlobal('navigator', { locks: fakeLocks() });
  const [gone, stays] = [page(), page()];
  localStorage.setItem('aiyori.document.ada.d2', JSON.stringify(kept(3)));
  const first = takeShelf('ada', 'd2', gone.signal);
  await Promise.resolve();
  gone.abort();
  const second = takeShelf('ada', 'd2', stays.signal);
  await first;
  expect((await second).get()).toEqual(kept(3));
});

test('each tab keeps a document’s edits apart, and what a closed one left is found again', async () => {
  vi.stubGlobal('navigator', { locks: fakeLocks() });
  const [first, second, third] = [page(), page(), page()];
  const a = await takeShelf('ada', 'd1', first.signal);
  const b = await takeShelf('ada', 'd1', second.signal);
  a.put(kept(1));
  b.put(kept(2));
  expect(a.lasting()).toBe(true);
  expect(a.get()).toEqual(kept(1));

  // The page that closes first, sends what is left; only then is it free.
  let sent: () => void = () => undefined;
  b.until(new Promise<void>((resolve) => (sent = resolve)));
  second.abort();
  const taken = vi.fn();
  const next = takeShelf('ada', 'd1', third.signal);
  void next.then(taken);
  await new Promise((resolve) => setTimeout(resolve));
  expect(taken).not.toHaveBeenCalled();
  sent();
  expect((await next).get()).toEqual(kept(2));
  // Another person on this device never sees any of it.
  expect((await takeShelf('ben', 'd1', page().signal)).get()).toBeUndefined();
});

const wrote = (text: string): Kept => ({
  version: 0,
  confirmed: emptyDocument,
  steps: [
    {
      step: { stepType: 'replace', from: 1, to: 1, slice: { content: [{ type: 'text', text }] } },
    },
  ],
});
const entry = (n: number) => `aiyori.document.ada.d3${n === 0 ? '' : `.${String(n)}`}`;

test('what further closed tabs left is sent too, not what an open one keeps', async () => {
  vi.stubGlobal('navigator', { locks: fakeLocks() });
  for (const [i, text] of ['one ', 'two ', 'three '].entries())
    localStorage.setItem(entry(i), JSON.stringify(wrote(text)));
  await takeShelf('ada', 'd3', page().signal);
  const server = new Server();
  await sendLeft('ada', 'd3', server.wire, (shelf) => shelf);
  expect(server.commits).toHaveLength(2);
  expect(server.doc.textContent).toContain('two ');
  expect(server.doc.textContent).toContain('three ');
  expect(localStorage.getItem(entry(0))).not.toBeNull();
  expect(localStorage.getItem(entry(1))).toBeNull();
  expect(localStorage.getItem(entry(2))).toBeNull();
});

test('what the server refuses stays and is said, so it is not sent at every pause', async () => {
  vi.stubGlobal('navigator', { locks: fakeLocks() });
  localStorage.setItem(entry(0), JSON.stringify(wrote('mine ')));
  localStorage.setItem(entry(1), JSON.stringify(wrote('refused ')));
  await takeShelf('ada', 'd3', page().signal);
  const server = new Server();
  server.failing = new ProblemError(422, 'Unprocessable');
  expect(await sendLeft('ada', 'd3', server.wire, (shelf) => shelf)).toBe(true);
  expect(localStorage.getItem(entry(1))).not.toBeNull();
  // A server that does not answer may take it later.
  server.failing = new Unreachable(new Error('offline'));
  expect(await sendLeft('ada', 'd3', server.wire, (shelf) => shelf)).toBe(false);
  server.failing = undefined;
  expect(await sendLeft('ada', 'd3', server.wire, (shelf) => shelf)).toBe(false);
  expect(localStorage.getItem(entry(1))).toBeNull();
});

test('what another release kept is left alone, and the page has a shelf beside it', async () => {
  vi.stubGlobal('navigator', { locks: fakeLocks() });
  localStorage.setItem(entry(0), '{"later":true}');
  const shelf = await takeShelf('ada', 'd3', page().signal);
  shelf.put(kept(1));
  shelf.clear();
  expect(shelf.lasting()).toBe(true);
  expect(localStorage.getItem(entry(0))).toBe('{"later":true}');
  forgetDocument('ada', 'd3');
  expect(localStorage.getItem(entry(0))).toBeNull();
});

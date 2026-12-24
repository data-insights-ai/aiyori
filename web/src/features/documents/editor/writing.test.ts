// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Editor } from '@tiptap/core';
import { TextSelection } from '@tiptap/pm/state';
import { addColumnAfter, addRowAfter, deleteColumn, deleteRow } from '@tiptap/pm/tables';
import { afterEach, beforeEach, expect, test, vi } from 'vitest';

import { Unreachable } from '../../../api/problem';
import {
  caretNews,
  fromServer,
  type Kept,
  peopleIn,
  resume,
  Session,
  type Shelf,
  standingOf,
} from '../together';
import { gathers, retryAfter } from '../together/session';
import { Server } from '../together/testing';
import { depth, maxDepth, takes } from '../accepted';
import { documentExtensions } from './extensions';

// Several real editors on one document: what the trial of the engine
// showed in browsers, kept as tests.

const open: Person[] = [];

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  for (const p of open.splice(0)) void p.close();
  vi.useRealTimers();
});

class Person {
  readonly editor: Editor;
  readonly session: Session;
  /** While set, the server cannot be reached. */
  offline = false;
  /** Loses the answer to every nth commit. */
  loses = 0;
  #sent = 0;

  constructor(
    readonly server: Server,
    private readonly store: { kept?: Kept | undefined } = {},
  ) {
    const { kept } = store;
    const start = {
      version: kept?.version ?? server.commits.length,
      content: (kept?.confirmed ?? server.doc.toJSON()) as Record<string, unknown>,
    };
    this.editor = new Editor({
      element: document.body.appendChild(document.createElement('div')),
      extensions: documentExtensions({
        start,
        channelId: 'c1',
        placeholder: () => '',
        nameOf: (id) => id,
        onCaret: () => undefined,
        onKey: () => false,
        onLink: () => undefined,
        onComment: () => undefined,
      }),
      content: start.content,
      injectCSS: false,
    });
    if (kept) this.editor.view.dispatch(resume(this.editor.state, kept));
    const shelf: Shelf = {
      get: () => store.kept,
      put: (k) => (store.kept = k),
      clear: () => (store.kept = undefined),
      lasting: () => true,
      until: () => undefined,
    };
    const away = () => Promise.reject(new Unreachable(new Error('offline')));
    this.session = new Session(
      () => (this.editor.isDestroyed ? undefined : this.editor.view),
      {
        send: async (commit) => {
          if (this.offline) return away();
          const stored = await server.wire.send(commit);
          this.#sent += 1;
          return this.loses > 0 && this.#sent % this.loses === 0 ? away() : stored;
        },
        after: (version) => (this.offline ? away() : server.wire.after(version)),
      },
      shelf,
      () => undefined,
    );
    this.editor.on('transaction', ({ transaction }) => {
      if (transaction.docChanged && !fromServer(transaction)) this.session.changed();
    });
    open.push(this);
  }

  /** Puts the caret before a word, or at the end, and types. */
  type(text: string, before?: string) {
    const { state, view } = this.editor;
    let at = state.doc.content.size - 1;
    state.doc.descendants((n, pos) => {
      if (before !== undefined && n.isText && n.text?.includes(before))
        at = pos + n.text.indexOf(before);
    });
    view.dispatch(state.tr.setSelection(TextSelection.create(state.doc, at)));
    for (const c of text) view.dispatch(view.state.tr.insertText(c));
  }

  get text() {
    return this.editor.state.doc.textBetween(0, this.editor.state.doc.content.size, '\n');
  }

  /** Closes the page and opens it again on the same device. */
  async reload(): Promise<Person> {
    await this.close();
    open.splice(open.indexOf(this), 1);
    return new Person(this.server, this.store);
  }

  async close() {
    const closed = this.session.close();
    this.editor.destroy();
    await closed;
  }
}

/** Lets everyone send and hear until nothing is on its way. */
async function settle(people: Person[]) {
  for (let i = 0; i < 40; i++) {
    for (const p of people) p.session.heard();
    await vi.advanceTimersByTimeAsync(Math.max(gathers, retryAfter[0] ?? 0));
    const { length } = people[0]?.server.commits ?? [];
    const done = people.every(({ editor: { state } }) => {
      const s = standingOf(state);
      return s.unconfirmed.length === 0 && s.version === length;
    });
    if (done) return;
  }
  throw new Error('did not settle');
}

function expectTheSame(server: Server, people: Person[]) {
  server.doc.check();
  for (const p of people) expect(p.editor.state.doc.toJSON()).toEqual(server.doc.toJSON());
}

test('three people write in one sentence, each at their place, and every letter stays', async () => {
  const server = new Server();
  const people = [new Person(server), new Person(server), new Person(server)] as const;
  people[0].type('one two three');
  await settle([...people]);
  people[1].loses = 2;
  for (let i = 0; i < 12; i++) {
    people[0].type('a', 'two');
    people[1].type('b', 'three');
    people[2].type('c');
    if (i % 4 === 0) await vi.advanceTimersByTimeAsync(gathers);
  }
  await settle([...people]);
  expectTheSame(server, [...people]);
  expect(people[0].text).toBe(`one ${'a'.repeat(12)}two ${'b'.repeat(12)}three${'c'.repeat(12)}`);
});

test('undo takes back only one’s own edits, and redo brings them back', async () => {
  const server = new Server();
  const [a, b] = [new Person(server), new Person(server)];
  a.type('start end');
  await settle([a, b]);
  vi.advanceTimersByTime(1000);
  a.type('mine ', 'end');
  b.type('theirs ', 'start');
  await settle([a, b]);
  expect(a.text).toBe('theirs start mine end');
  a.editor.commands.undoOwn();
  await settle([a, b]);
  expect(b.text).toBe('theirs start end');
  a.editor.commands.redoOwn();
  await settle([a, b]);
  expectTheSame(server, [a, b]);
  expect(b.text).toBe('theirs start mine end');
});

test('what was written offline lasts over a reload and joins what others wrote', async () => {
  const server = new Server();
  let a = new Person(server);
  const b = new Person(server);
  a.type('top');
  await settle([a, b]);
  a.offline = true;
  a.type('offline ', 'top');
  b.type(' online');
  await vi.advanceTimersByTimeAsync(gathers);
  a = await a.reload();
  a.type('later ', 'top');
  await settle([a, b]);
  expectTheSame(server, [a, b]);
  expect(b.text).toBe('offline later top online');
});

/** The same numbers in every run. */
function random(seed: number) {
  let s = seed;
  return (below: number) => {
    s = (Math.imul(s, 1_103_515_245) + 12_345) & 0x7fffffff;
    return (s >>> 8) % below;
  };
}

/** One edit of any kind at any place. */
function edit(p: Person, pick: (below: number) => number) {
  const { editor } = p;
  const at = 1 + pick(Math.max(1, editor.state.doc.content.size - 1));
  editor.commands.setTextSelection(at);
  const to = Math.min(at + pick(12), editor.state.doc.content.size - 1);
  const { state, view } = editor;
  const edits = [
    () => editor.commands.insertContent('word '),
    () => editor.commands.insertContent('x'),
    () => editor.commands.keyboardShortcut('Enter'),
    () => editor.commands.deleteRange({ from: Math.min(at, to), to }),
    () => editor.commands.toggleBulletList(),
    () => editor.commands.toggleTaskList(),
    () => editor.commands.toggleHeading({ level: 2 }),
    () => editor.commands.toggleBlockquote(),
    () => editor.commands.insertTable({ rows: 2, cols: 2, withHeaderRow: true }),
    () => addRowAfter(state, view.dispatch),
    () => addColumnAfter(state, view.dispatch),
    () => deleteRow(state, view.dispatch),
    () => deleteColumn(state, view.dispatch),
    () =>
      editor
        .chain()
        .setTextSelection({ from: Math.min(at, to), to })
        .toggleBold()
        .run(),
    () => editor.commands.undoOwn(),
    () => editor.commands.redoOwn(),
  ];
  edits[pick(edits.length)]?.();
}

test.each([1, 2, 3, 4, 5, 6])(
  'any edits, with tables, undo, lost answers and time offline, end the same for all (%i)',
  async (seed) => {
    const server = new Server();
    const people = [new Person(server), new Person(server), new Person(server)];
    const pick = random(seed);
    for (let round = 0; round < 30; round++) {
      for (const p of people) {
        p.offline = p === people[0] && round > 8 && round < 16;
        p.loses = seed % 2 === 0 ? 3 : 0;
        for (let n = pick(4); n > 0; n--) edit(p, pick);
        if (pick(2) === 0) p.session.heard();
      }
      await vi.advanceTimersByTimeAsync(gathers / 2);
    }
    await settle(people);
    expectTheSame(server, people);
  },
);

test('another person’s caret shows with their name, moves with the text and goes when they leave', async () => {
  const server = new Server();
  const [a, b] = [new Person(server), new Person(server)];
  a.type('hello world');
  await settle([a, b]);
  const told = (place: object) => {
    const news = caretNews(a.editor.state, {
      type: 'document.caret',
      userId: 'bob',
      ...place,
    });
    if (news) a.editor.view.dispatch(news);
  };
  told({ version: server.commits.length, anchor: 7, head: 7 });
  expect(peopleIn(a.editor.state)).toEqual(['bob']);
  a.type('big ', 'world');
  a.type('oh ', 'hello');
  const caret = a.editor.view.dom.querySelector('.caret');
  expect(caret).toHaveTextContent('bob');
  expect(caret?.previousSibling?.textContent).toBe('oh hello ');
  told({ version: server.commits.length });
  expect(peopleIn(a.editor.state)).toEqual([]);
  expect(a.editor.view.dom.querySelector('.caret')).toBeNull();
});

test('a number the server does not take starts no list', () => {
  const typed = (text: string) => {
    const { editor } = new Person(new Server());
    const { view } = editor;
    for (const c of text) {
      const at = view.state.selection.from;
      const taken = view.someProp('handleTextInput', (f) =>
        f(view, at, at, c, () => view.state.tr.insertText(c, at, at)),
      );
      if (!taken) view.dispatch(view.state.tr.insertText(c, at, at));
    }
    return editor.state.doc.firstChild?.type.name;
  };
  expect(typed('3. ')).toBe('orderedList');
  expect(typed('4915112345678. ')).toBe('paragraph');
});

test('blocks nest no deeper than the server takes', () => {
  const { editor } = new Person(new Server());
  for (let i = 0; i < 40; i++) editor.commands.wrapIn('blockquote');
  expect(depth(editor.state.doc)).toBe(maxDepth);
});

test('plain text loses the NUL the server refuses, in a code block too', () => {
  vi.stubGlobal('ClipboardEvent', Event);
  const a = new Person(new Server());
  const { editor } = a;
  editor.view.pasteText('one\u0000two');
  expect(a.text).toContain('onetwo');
  editor.commands.setCodeBlock();
  editor.view.pasteText('\u0000');
  editor.view.pasteText('three\u0000four');
  expect(a.text).toContain('onetwothreefour');
  expect(takes(editor.state.doc)).toBe(true);
  // An edit that brings one another way is not made.
  editor.view.dispatch(editor.state.tr.insertText('x\u0000', 1));
  expect(a.text).toContain('onetwothreefour');
  expect(takes(editor.state.doc)).toBe(true);
  const { schema } = editor;
  expect(
    takes(schema.node('doc', null, [schema.node('paragraph', null, [schema.text('\u0000')])])),
  ).toBe(false);
});

test('pasted content keeps only what the server takes', () => {
  // jsdom has none.
  vi.stubGlobal('ClipboardEvent', Event);
  const a = new Person(new Server());
  a.editor.view.pasteHTML(
    '<p><a href="javascript:alert(1)">bad</a> <a href="https://example.org/" title="x">good</a></p>' +
      '<table><tr><td colspan="500" style="text-align: justify">cell</td></tr></table>',
  );
  const { state } = a.editor;
  const links: string[] = [];
  state.doc.descendants((n) => {
    for (const m of n.marks) if (m.type.name === 'link') links.push(String(m.attrs.href));
    if (n.type.name === 'tableCell') expect(n.attrs).toMatchObject({ colspan: 1, colwidth: null });
  });
  expect(links).toEqual(['https://example.org/']);
  expect(a.text).toContain('bad good');
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Editor } from '@tiptap/core';
import { afterEach, expect, test } from 'vitest';

import { emptyDocument } from '../schema';
import { noHooks } from '../together/testing';
import { documentExtensions } from './extensions';
import { toggleWrap } from './formats';

let e: Editor;
const editor = () => {
  e = new Editor({
    element: document.createElement('div'),
    extensions: documentExtensions({ ...noHooks, start: { version: 0, content: emptyDocument } }),
    content: emptyDocument,
    injectCSS: false,
  });
  return e;
};
afterEach(() => {
  e.destroy();
});

const type = (text: string) => {
  for (const char of text) {
    const { from, to } = e.state.selection;
    const insert = () => e.state.tr.insertText(char, from, to);
    if (!e.view.someProp('handleTextInput', (f) => f(e.view, from, to, char, insert)))
      e.view.dispatch(insert());
  }
};
/** Pastes plain text as the browser does; jsdom has no ClipboardEvent. */
const paste = (text: string) => {
  const getData = (kind: string) => (kind === 'text/plain' ? text : '');
  const event = Object.assign(new Event('paste', { bubbles: true, cancelable: true }), {
    clipboardData: { getData, files: [], items: [], types: ['text/plain'] },
  });
  e.view.dom.dispatchEvent(event);
};
const blocks = () => e.state.doc.content.content.map((n) => n.type.name);

test.each(['blockquote', 'callout'])('%s goes on and off for the whole text', (name) => {
  editor().commands.insertContent('<p>one</p><p>two</p>');
  e.commands.selectAll();
  toggleWrap(e.chain(), name, {}).run();
  expect(blocks()).toEqual([name]);
  e.commands.selectAll();
  toggleWrap(e.chain(), name, {}).run();
  expect(blocks()).toEqual(['paragraph', 'paragraph']);
});

test.each([
  ['- [ ] do', false],
  ['- [x] do', true],
  ['[x] do', true],
])('%s typed is a task', (text, checked) => {
  editor();
  type(text);
  expect(blocks()).toEqual(['taskList']);
  const item = e.state.doc.firstChild?.firstChild;
  expect([item?.textContent, item?.attrs.checked]).toEqual(['do', checked]);
});

test('plain text pasted is read as Markdown', () => {
  editor();
  paste(
    '# Plan\n\n- a\n- b\n\n1. one\n\n- [x] done\n\n**b** and `c`\n\n> q\n\n```go\nx := 1\n```\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\nend',
  );
  expect(blocks()).toEqual([
    'heading',
    'bulletList',
    'orderedList',
    'taskList',
    'paragraph',
    'blockquote',
    'codeBlock',
    'table',
    'paragraph',
  ]);
  expect(e.getHTML()).toContain('<strong>b</strong>');
});

test('a word pasted stays in its line, and what is unsafe stays out', () => {
  editor();
  type('Hello ');
  paste('**world**');
  expect(e.getHTML()).toBe('<p>Hello <strong>world</strong></p>');
  e.commands.clearContent();
  paste('[x](javascript:alert(1)) ![pic](https://example.com/a.png) <b onclick="x">hi</b>');
  expect(e.getHTML()).not.toMatch(/javascript:|<img|onclick/);
  expect(e.state.doc.textContent).toContain('x');
});

test('the keyboard reaches a table where one only reads', () => {
  editor().commands.insertTable({ rows: 1, cols: 1 });
  const table = e.view.dom.querySelector('.tableWrapper');
  expect(table?.hasAttribute('tabindex')).toBe(false);
  e.setEditable(false);
  expect(table?.getAttribute('tabindex')).toBe('0');
});

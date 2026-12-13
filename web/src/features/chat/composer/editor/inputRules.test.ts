// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Editor } from '@tiptap/core';

import { markdownOf } from './messageMarkdown';
import { messageExtensions } from './messageEditor';

// The Markdown one types turns into its format as it is typed (Tiptap's
// input rules), and the message keeps it as Markdown.

function editor() {
  return new Editor({
    // Mounted, as in the app: a rule after a line break reads the view.
    element: document.createElement('div'),
    extensions: messageExtensions({
      placeholder: () => '',
      nameOf: () => undefined,
      onCaret: () => undefined,
      onKey: () => false,
      onLink: () => undefined,
    }),
  });
}

/** Types text a character at a time, as a keyboard does: each one goes
 * through the input rules first, and is inserted when none took it. */
function type(e: Editor, text: string) {
  for (const char of text) {
    const view = e.view;
    const { from, to } = view.state.selection;
    const taken = view.someProp('handleTextInput', (f) =>
      f(view, from, to, char, () => view.state.tr.insertText(char, from, to)),
    );
    if (!taken) view.dispatch(view.state.tr.insertText(char, from, to));
  }
}

const typed = (text: string) => {
  const e = editor();
  type(e, text);
  // What follows a closing mark (the space that ended it) stays text.
  const result = { html: e.getHTML(), markdown: markdownOf(e).trimEnd() };
  e.destroy();
  return result;
};

test.each([
  ['**bold** ', '<strong>bold</strong>', '**bold**'],
  ['__bold__ ', '<strong>bold</strong>', '**bold**'],
  ['*italic* ', '<em>italic</em>', '*italic*'],
  ['_italic_ ', '<em>italic</em>', '*italic*'],
  ['~~gone~~ ', '<s>gone</s>', '~~gone~~'],
  ['`make release` ', '<code class="md-code">make release</code>', '`make release`'],
  [
    '[docs](https://example.com/docs) ',
    'href="https://example.com/docs"',
    '[docs](https://example.com/docs)',
  ],
])('%s turns into its format', (input, html, markdown) => {
  const out = typed(input);
  expect(out.html).toContain(html);
  expect(out.markdown).toBe(markdown);
});

test.each([
  ['# Plan', '<h1', '# Plan'],
  ['## Plan', '<h2', '## Plan'],
  ['### Plan', '<h3', '### Plan'],
  ['- one', '<ul', '- one'],
  ['* one', '<ul', '- one'],
  ['1. first', '<ol', '1. first'],
  ['> quoted', '<blockquote', '> quoted'],
  ['```\ncode', '<pre', '```\ncode\n```'],
  ['[ ] task', 'data-type="taskList"', '- [ ] task'],
])('%j at a line start makes its block', (input, html, markdown) => {
  const out = typed(input);
  expect(out.html).toContain(html);
  expect(out.markdown).toBe(markdown);
});

test('--- makes a rule', () => {
  const e = editor();
  type(e, 'above');
  e.commands.enter();
  type(e, '---');
  expect(e.getHTML()).toContain('<hr');
  expect(markdownOf(e)).toMatch(/^above\n\n---/);
  e.destroy();
});

test('Enter adds a line, and a block typed at its start begins there', () => {
  for (const [line, html, markdown] of [
    ['- next', '<ul><li><p>next</p></li></ul>', 'above\n\n- next'],
    ['1. next', '<ol><li><p>next</p></li></ol>', 'above\n\n1. next'],
    ['# next', '<h1 class="md-heading">next</h1>', 'above\n\n# next'],
    ['> next', '<blockquote><p>next</p></blockquote>', 'above\n\n> next'],
    ['-next', '<p>above<br>-next</p>', 'above\n-next'],
  ] as const) {
    const e = editor();
    type(e, 'above');
    e.commands.enter();
    type(e, line);
    expect(e.getHTML(), line).toContain(html);
    expect(markdownOf(e), line).toBe(markdown);
    e.destroy();
  }
});

test('one undo takes a block typed after a line break back to the line', () => {
  for (const undo of ['Mod+Z', 'Backspace'] as const) {
    const e = editor();
    type(e, 'above');
    e.commands.enter();
    type(e, '- ');
    expect(e.getHTML(), undo).toContain('<ul>');
    if (undo === 'Mod+Z') e.commands.undo();
    else {
      const backspace = new KeyboardEvent('keydown', { key: 'Backspace' });
      e.view.someProp('handleKeyDown', (f) => f(e.view, backspace));
    }
    expect(e.getHTML(), undo).toMatch(/^<p>above<br>-\s?<\/p>$/);
    e.destroy();
  }
});

test('Enter in a list makes the next item', () => {
  const e = editor();
  type(e, '- one');
  e.commands.enter();
  type(e, 'two');
  expect(markdownOf(e)).toBe('- one\n- two');
  e.destroy();
});

test('a link to an address that is not allowed stays text', () => {
  expect(typed('[x](javascript:alert(1)) ').html).not.toContain('href');
});

test('the keys format the text: Mod+B, I, Shift+X, E, and Mod+K asks for a link', () => {
  const asked: string[] = [];
  const e = new Editor({
    extensions: messageExtensions({
      placeholder: () => '',
      nameOf: () => undefined,
      onCaret: () => undefined,
      onKey: () => false,
      onLink: () => asked.push('link'),
    }),
  });
  type(e, 'word');
  e.commands.selectAll();
  const press = (key: string, shift = false) =>
    e.view.someProp('handleKeyDown', (f) =>
      f(
        e.view,
        new KeyboardEvent('keydown', {
          key,
          // eslint-disable-next-line @typescript-eslint/no-deprecated -- browsers still send it, and ProseMirror's keymap reads it for a shifted letter (Mod-Shift-x)
          keyCode: key.toUpperCase().charCodeAt(0),
          ctrlKey: true,
          shiftKey: shift,
        }),
      ),
    );
  press('b');
  press('i');
  press('X', true);
  expect(markdownOf(e)).toBe('***~~word~~***');
  press('e');
  expect(e.isActive('code')).toBe(true);
  press('k');
  expect(asked).toEqual(['link']);
  e.destroy();
});

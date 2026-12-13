// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen } from '@testing-library/react';
import { Editor } from '@tiptap/core';
import { EditorContent } from '@tiptap/react';

import { matchOnly } from '../../../../test/media';

import { escapeText } from '../../markdown';
import { markdownOf } from './messageMarkdown';
import { messageExtensions, useMessageEditor } from './messageEditor';

const carla = '0193a5d0-0000-7000-8000-000000000003';

function editor() {
  return new Editor({
    extensions: messageExtensions({
      placeholder: () => '',
      nameOf: (id) => (id === carla ? 'Carla Reyes' : id === 'channel' ? 'channel' : undefined),
      onCaret: () => undefined,
      onKey: () => false,
      onLink: () => undefined,
    }),
  });
}

const roundTrip = (e: Editor, markdown: string) => {
  e.commands.setContent(markdown, { contentType: 'markdown' });
  return markdownOf(e);
};

test('a text is escaped only where it would format', () => {
  expect(escapeText('snake_case and _this_ 2*3')).toBe('snake_case and \\_this\\_ 2\\*3');
  expect(escapeText('[fake:call] ~x `y` [a](b)')).toBe('[fake:call] \\~x \\`y\\` [a\\](b)');
  expect(escapeText('see https://example.com/a_b*c?x=1&y=2 <@channel> & x<y')).toBe(
    'see https://example.com/a_b*c?x=1&y=2 <@channel> & x<y',
  );
});

test('Markdown keeps what a message holds, mentions as their tokens', () => {
  const e = editor();
  for (const markdown of [
    `Thanks <@${carla}> and <@channel>`,
    '**bold** *italic* ~~gone~~ `code`',
    '# Plan\n\n- one\n- two\n\n1. first\n\n> quoted',
    '```go\nfunc main() {}\n```',
    '[docs](https://example.com/docs) and https://example.com/a_b',
    // A table's columns are padded to one width.
    '| a   | b   |\n| --- | --- |\n| 1   | 2   |',
    '![gif](https://media.example/x.gif)',
    'line one\nline two',
  ]) {
    expect(roundTrip(e, markdown)).toBe(markdown);
  }
  expect(e.getText()).toContain('line one');
  // Someone unknown keeps their token as text.
  expect(roundTrip(e, '<@0193a5d0-0000-7000-8000-00000000ffff> hi')).toBe(
    '<@0193a5d0-0000-7000-8000-00000000ffff> hi',
  );
  e.destroy();
});

test('a mention reads as its name and is written as its token', () => {
  const e = editor();
  e.commands.setContent(`Ask <@${carla}>`, { contentType: 'markdown' });
  expect(e.getText()).toBe('Ask @Carla Reyes');
  expect(e.view.dom.querySelector('[data-mention]')).toHaveTextContent('@Carla Reyes');
  e.destroy();
});

/** Types the text in an empty editor, `⏎` as Enter (a new paragraph, a
 * phone's new line) and `⇧` as Shift+Enter (a hard break, at a desk). */
function typed(e: Editor, keys: string) {
  e.commands.clearContent();
  for (const key of keys) {
    if (key === '⏎') e.commands.splitBlock();
    else if (key === '⇧') e.commands.setHardBreak();
    else e.commands.insertContent(key);
  }
  return markdownOf(e);
}

test('a paragraph is a blank line, a hard break a line break, as typed', () => {
  const e = editor();
  for (const [keys, markdown] of [
    ['a⏎b', 'a\n\nb'],
    ['a⇧b', 'a\nb'],
    ['a⏎⏎b', 'a\n\n\nb'],
    ['a⏎⏎⏎b', 'a\n\n\n\nb'],
    ['a⇧⇧b', 'a\n\nb'],
    ['a⇧⇧⇧b', 'a\n\n\nb'],
    // More than two empty lines are two, as in Slack.
    ['a⏎⏎⏎⏎⏎⏎b', 'a\n\n\n\nb'],
    ['a⇧⇧⇧⇧⇧⇧b', 'a\n\n\n\nb'],
    // Empty lines before and after the text go.
    ['⏎⏎a⏎b⏎⏎', 'a\n\nb'],
    ['⇧a⇧', 'a'],
    // A line that would start another block reads as the text it is.
    ['a⇧# b', 'a\n\\# b'],
    ['a⇧> b', 'a\n\\> b'],
    ['a⇧- b', 'a\n\\- b'],
    ['a⇧1. b', 'a\n1\\. b'],
    ['a⇧===', 'a\n\\==='],
    ['a⇧---', 'a\n\\---'],
    ['a⏎# b', 'a\n\n\\# b'],
  ] as const) {
    expect(typed(e, keys), keys).toBe(markdown);
    // Editing a message reads it back as it was written.
    expect(roundTrip(e, markdown), keys).toBe(markdown);
  }
  e.destroy();
});

test('blocks keep the blank line Markdown needs, and code keeps its own', () => {
  const e = editor();
  for (const markdown of [
    '- one\n- two\n\nafter',
    '- one\n- two\n\n\nafter one empty line',
    '> quoted\n\nsaid',
    'before\n\n```\nx\n\n\n\n\ny\n```\n\nafter',
    '# Plan\n\nfirst\nsecond',
  ]) {
    expect(roundTrip(e, markdown)).toBe(markdown);
  }
  e.destroy();
});

/** A field on the message editor, with a placeholder. */
function Field({ placeholder }: { placeholder: string }) {
  const { editor } = useMessageEditor({
    value: '',
    onChange: () => undefined,
    nameOf: () => undefined,
    placeholder,
    attributes: { role: 'textbox', 'aria-label': 'Message', 'aria-placeholder': placeholder },
    onKey: () => false,
  });
  return <EditorContent editor={editor} />;
}

test('on a phone, a new placeholder shows in the empty field and its attributes at once', () => {
  matchOnly('(max-width: 720px)');
  const { rerender } = render(<Field placeholder="Message the thread" />);
  rerender(<Field placeholder="Email to grace@customer.example" />);
  const field = screen.getByRole('textbox', { name: 'Message' });
  expect(field).toHaveAttribute('aria-placeholder', 'Email to grace@customer.example');
  expect(field.querySelector('[data-placeholder]')).toHaveAttribute(
    'data-placeholder',
    'Email to grace@customer.example',
  );
});

test('a table stands one blank line from its neighbours; other blocks keep their lines', () => {
  const e = editor();
  e.commands.setContent('before\n\n| a | b |\n| --- | --- |\n| 1 | 2 |\n\nafter', {
    contentType: 'markdown',
  });
  expect(markdownOf(e)).toBe('before\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n\nafter');
  e.commands.setContent({
    type: 'doc',
    content: [
      { type: 'paragraph', content: [{ type: 'text', text: 'a' }] },
      {
        type: 'heading',
        attrs: { level: 1 },
        content: [{ type: 'hardBreak' }, { type: 'hardBreak' }],
      },
      { type: 'paragraph', content: [{ type: 'text', text: 'b' }] },
    ],
  });
  // A heading of line breaks keeps them.
  expect(markdownOf(e)).toBe('a\n\n# \n\n\n\nb');
  e.destroy();
});

test('code that holds backticks keeps them: its fence is longer than any inside', () => {
  const e = editor();
  for (const markdown of [
    '````\n```js\nconst a = 1;\n```\n````',
    '`````md\n# Readme\n\n````\n```\nnested\n```\n````\n`````',
    'Write ``a `tick` here`` inline',
  ]) {
    expect(roundTrip(e, markdown)).toBe(markdown);
  }
  e.destroy();
});

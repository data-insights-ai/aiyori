// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen, within } from '@testing-library/react';

import { Markdown } from './Markdown';

test('Markdown renders GFM, and HTML as the text it is', () => {
  const { container } = render(
    <Markdown
      id="m1"
      text={[
        '**bold** _italic_ ~~gone~~ `code`',
        '',
        '- one',
        '- two',
        '',
        '> quoted',
        '',
        '```js',
        'const x = 1;',
        '```',
        '',
        'See https://example.org and [docs](https://example.org/docs).',
        '',
        '<img src=x onerror="alert(1)"><script>alert(2)</script><b>raw</b>',
        '',
        '[click](javascript:alert(3)) ![pixel](https://example.org/p.gif)',
      ].join('\n')}
    />,
  );
  expect(screen.getByText('bold').tagName).toBe('STRONG');
  expect(screen.getByText('italic').tagName).toBe('EM');
  expect(screen.getByText('gone').tagName).toBe('DEL');
  expect(screen.getByText('code').tagName).toBe('CODE');
  expect(screen.getAllByRole('listitem')).toHaveLength(2);
  expect(container.querySelector('blockquote')).toHaveTextContent('quoted');
  // Highlighted or not yet (its highlighter loads once, on first use).
  expect(screen.getByRole('region', { name: 'Code in js' })).toHaveTextContent('const x = 1;');

  const autolink = screen.getByRole('link', { name: 'https://example.org' });
  expect(autolink).toHaveAttribute('href', 'https://example.org');
  expect(autolink).toHaveAttribute('target', '_blank');
  expect(autolink).toHaveAttribute('rel', 'noopener noreferrer nofollow');
  expect(screen.getByRole('link', { name: 'docs' })).toHaveAttribute(
    'href',
    'https://example.org/docs',
  );

  expect(container.querySelector('script, img, b, [onerror]')).toBeNull();
  expect(container).toHaveTextContent('<b>raw</b>');
  expect(screen.getByText('click').closest('a')?.getAttribute('href') ?? '').not.toMatch(
    /javascript/,
  );
  expect(screen.getByRole('link', { name: 'pixel' })).toHaveAttribute(
    'href',
    'https://example.org/p.gif',
  );
});

test('footnotes stay inside their rendering, also of one message shown twice', () => {
  const text = 'Tagged[^1].\n\n[^1]: After the integration run.';
  // The same message in the channel and as a thread's first message, and another one.
  const { container } = render(
    <>
      <Markdown id="m1" text={text} />
      <Markdown id="m1" text={text} />
      <Markdown id="m2" text={text} />
    </>,
  );
  const ids = [...container.querySelectorAll('[id]')].map((e) => e.id);
  expect(ids).toHaveLength(9);
  expect(new Set(ids).size).toBe(ids.length);
  for (const id of ids) expect(id).toMatch(/^m-m[12]-[A-Za-z0-9_-]+-(fn|fnref|footnote)/);

  const inside = (md: Element, ref: string | null) => md.querySelector(`[id="${ref ?? ''}"]`);
  const messages = [...container.querySelectorAll('.md')];
  expect(messages).toHaveLength(3);
  for (const md of messages) {
    const ref = md.querySelector('a[data-footnote-ref]');
    expect(ref).not.toHaveAttribute('target');
    expect(ref).not.toHaveAttribute('rel');
    expect(inside(md, ref?.getAttribute('href')?.slice(1) ?? null)).not.toBeNull();
    const label = inside(md, ref?.getAttribute('aria-describedby') ?? null);
    expect(label).toHaveTextContent('Footnotes');
    const back = within(md as HTMLElement).getByRole('link', { name: 'Back to reference 1' });
    expect(inside(md, back.getAttribute('href')?.slice(1) ?? null)).toBe(ref);
  }
});

/** The lines a message shows: a paragraph's text with a line per `<br>`,
 * and an empty paragraph as ''. */
function shownLines(container: HTMLElement): string[] {
  const paragraphs = container.querySelectorAll('.md > [role="paragraph"], .md > p');
  return [...paragraphs].flatMap((p) =>
    p.innerHTML.split('<br>').map((line) => line.replace(/&nbsp;|\u00a0/g, '').trim()),
  );
}

test('a message shows its lines, and each blank line after the first as an empty line', () => {
  for (const [text, lines] of [
    ['a\nb', ['a', 'b']],
    // The first blank line is the break between two paragraphs.
    ['a\n\nb', ['a', 'b']],
    ['a\n\n\nb', ['a', '', 'b']],
    ['a\n\n\n\nb', ['a', '', '', 'b']],
    // Two trailing spaces break a line too, and more empty lines than two
    // show as two.
    ['a  \nb', ['a', 'b']],
    ['a\n\n\n\n\n\n\nb', ['a', '', '', 'b']],
    ['\n\na\n\n', ['a']],
  ] as const) {
    const { container, unmount } = render(<Markdown id="m" text={text} />);
    expect(shownLines(container), JSON.stringify(text)).toEqual(lines);
    unmount();
  }
});

test('a code block keeps its blank lines', () => {
  const { container } = render(<Markdown id="m" text={'```\nx\n\n\ny\n```'} />);
  const lines = [...container.querySelectorAll('pre code > span')].map((l) => l.textContent);
  expect(lines).toEqual(['x', '', '', 'y']);
});

test('text in angle brackets shows as written, also at the start of a line', () => {
  const { container } = render(
    <Markdown id="m1" text={'Press <Enter> to send.\n\n<name> is your name\nsecond line'} />,
  );
  expect(container).toHaveTextContent('Press <Enter> to send.');
  expect(container).toHaveTextContent('<name> is your name');
  expect(container).toHaveTextContent('second line');
  expect(container.querySelector('enter, name')).toBeNull();
});

test('an HTML block keeps its empty lines as written', () => {
  const { container } = render(<Markdown id="m1" text={'<pre>\na\n\n\n\nb\n</pre>'} />);
  expect(container).toHaveTextContent('<pre>');
  expect(container).toHaveTextContent('b');
  expect(container.textContent).not.toContain('&nbsp;');
});

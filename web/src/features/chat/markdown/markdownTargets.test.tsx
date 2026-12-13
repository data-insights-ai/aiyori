// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { render, screen, within } from '@testing-library/react';

import { loadMarkdown, Markdown, MarkdownTargets } from './Markdown';

beforeAll(loadMarkdown);

const label = 'Where it leads';

/** The links the text renders, and the addresses its list of targets names. */
function renderedAndListed(text: string) {
  render(
    <>
      <div data-testid="text">
        <Markdown id="m1" text={text} />
      </div>
      <MarkdownTargets text={text} label={label} />
    </>,
  );
  // Every link the renderer made, footnote references aside.
  const rendered = [...screen.getByTestId('text').querySelectorAll('a[href]')]
    .map((a) => a.getAttribute('href') ?? '')
    .filter((href) => !href.startsWith('#'));
  const list = screen.queryByRole('list', { name: label });
  const listed = list
    ? within(list)
        .getAllByRole('listitem')
        .map((li) => li.textContent)
    : [];
  return { rendered, listed };
}

test.each([
  [
    'a link in a fence in a quote, after blank lines',
    '> ```\n> a\n>\n>\n> ```\n> [q](https://q.example/)\n\n\n> [r](https://r.example/)',
  ],
  [
    'a link in a list fence with blank lines',
    '- ```\n  a\n\n\n  ```\n- [l](https://l.example/)\n\n\n[after](https://after.example/)',
  ],
  [
    'text that looks like HTML around a link',
    '<div>\n\n[h](https://h.example/)\n\n</div> <a href="https://raw.example/">raw</a>',
  ],
  ['line breaks inside a link', 'one\ntwo [b\nc](https://b.example/)\nthree'],
  [
    'autolinks, bare and in brackets',
    'see https://bare.example/x and <https://angle.example/y> and www.www.example',
  ],
  [
    'reference-style links and an image',
    '[ref][1] and [also]\n\n![pic](https://img.example/p.png)\n\n[1]: https://ref.example/\n[also]: https://also.example/',
  ],
  ['a footnote with a link', 'text[^1]\n\n[^1]: [foot](https://foot.example/)'],
])('every link the text renders is listed: %s', (_, text) => {
  const { rendered, listed } = renderedAndListed(text);
  expect(rendered.length).toBeGreaterThan(0);
  for (const href of rendered) expect(listed).toContain(href);
});

test('a link whose text names another address is listed by where it leads', () => {
  const { listed } = renderedAndListed('[https://bank.example/](https://evil.example/steal)');
  expect(listed).toEqual(['https://evil.example/steal']);
});

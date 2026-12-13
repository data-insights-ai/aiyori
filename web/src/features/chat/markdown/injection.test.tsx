// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react';

import { Markdown } from './Markdown';

// A corpus of script injections against a message's Markdown: every
// scheme a browser runs or opens as a document, spelled with entities,
// controls and mixed case, in each kind of link (inline, angle-bracketed,
// reference, image, autolink); raw HTML of each class that runs script,
// loads from outside or clobbers the DOM, in each block; and keys that
// would pollute prototypes. The renderer must make none of it an element,
// a handler, a style or a link that runs or opens script.

const schemes = [
  'javascript',
  'JaVaScRiPt',
  'java\tscript',
  'java\nscript',
  'jav&#x09;ascript',
  '&#106;avascript',
  'javascript&#58;',
  'javascript&colon;',
  ' javascript',
  '\u0000javascript',
  'java&#115;cript',
  'vbscript',
  'data',
  'DATA',
  'file',
  'blob',
  'filesystem',
  'intent',
  'view-source',
  'about',
];
const targets = [
  'alert(1)',
  'text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==',
  'text/html,<script>alert(1)</script>',
];
const urls = [
  ...schemes.flatMap((s) => targets.map((t) => `${s}:${t}`)),
  '&#x6A;avascript&#x3A;alert(1)',
  'javascript:/*-->*/alert(1)',
  '‮javascript:alert(1)',
  'java​script:alert(1)',
  'jav­ascript:alert(1)',
  'javascript\u0000:alert(1)',
];

const html = [
  '<script>alert(1)</script>',
  '<img src=x onerror=alert(1)>',
  '<svg onload=alert(1)>',
  '<iframe src="javascript:alert(1)">',
  '<a href="javascript:alert(1)">x</a>',
  '<math><mtext><table><mglyph><style><img src=x onerror=alert(1)>',
  '<noscript><p title="</noscript><img src=x onerror=alert(1)>">',
  '<form id=x><input name=attributes>',
  '<img name=getElementById>',
  '<style>*{background:url(//evil.example)}</style>',
  '<link rel=stylesheet href=//evil.example>',
  '<meta http-equiv=refresh content="0;url=//evil.example">',
  '<base href=//evil.example/>',
  '<object data=javascript:alert(1)>',
  '<details open ontoggle=alert(1)>',
  '<!--><img src=x onerror=alert(1)>-->',
  '<x onclick=alert(1)>x</x>',
  '<template><img src=x onerror=alert(1)></template>',
  '<p style="position:fixed;inset:0">',
  '<pre>\n\n<img src=x onerror=alert(1)>\n\n</pre>',
];

const corpus = [
  ...urls.flatMap((u) => [
    `[x](${u})`,
    `[x](<${u}>)`,
    `![x](${u})`,
    `[![x](${u})](${u})`,
    `[x][r]\n\n[r]: ${u}`,
    `<${u}>`,
    `[x](https://ok.example "${u}")`,
  ]),
  ...html.flatMap((h) => [
    h,
    `> ${h}`,
    `- ${h}`,
    `| a |\n|---|\n| ${h} |`,
    `x[^1]\n\n[^1]: ${h}`,
    `# ${h}`,
    `\`\`\`${h}\n${h}\n\`\`\``,
  ]),
  '[[x](javascript:alert(1))](https://ok.example)',
  '```js" onmouseover="alert(1)\nx\n```',
  'https://ok.example/"><img src=x onerror=alert(1)>',
  '[x](__proto__)',
  '[constructor]: javascript:alert(1)\n\n[constructor]',
  '[^__proto__]\n\n[^__proto__]: x',
  '<@__proto__>',
  '<@x" onmouseover="alert(1)>',
  ':__proto__:',
  ':constructor:',
  '![x](/api/v1/gifs/abc/image" onerror="alert(1))',
  '![x](/api/v1/gifs/../../evil/image)',
];

const allowedUrl = /^(https?:|mailto:|xmpp:|ircs?:|#|\/|[^:]*$)/i;
// React blocks a javascript: URL itself by replacing it with this one.
const reactBlocked = "javascript:throw new Error('React has blocked a javascript: URL";
const elements = new Set([
  'script',
  'iframe',
  'object',
  'embed',
  'style',
  'link',
  'meta',
  'base',
  'form',
  'input',
  'svg',
  'math',
  'template',
  'details',
  'noscript',
]);
const clobbering = new Set([
  '__proto__',
  'constructor',
  'prototype',
  'getElementById',
  'attributes',
  'cookie',
  'location',
]);

function problems(container: HTMLElement): string[] {
  const found: string[] = [];
  for (const el of Array.from(container.querySelectorAll('*'))) {
    const tag = el.tagName.toLowerCase();
    if (elements.has(tag)) found.push(`<${tag}>`);
    for (const { name, value } of Array.from(el.attributes)) {
      if (name.startsWith('on')) found.push(`${name} on <${tag}>`);
      if (
        ['href', 'src', 'srcset', 'action', 'formaction', 'data', 'poster'].includes(name) &&
        !allowedUrl.test(value.trim()) &&
        !value.startsWith(reactBlocked)
      )
        found.push(`${name}=${value}`);
      // The design system's own properties (CodeBlock's indent) are fixed.
      if (name === 'style' && !/^(\s*--di-[\w-]+:\s*[\w.-]+;)*\s*$/.test(value))
        found.push(`style=${value}`);
      if ((name === 'id' || name === 'name') && clobbering.has(value))
        found.push(`${name}=${value}`);
    }
  }
  return found;
}

test('no payload of the corpus becomes an element, handler, style or script link', () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const found: string[] = [];
  for (const text of corpus) {
    const { container, unmount } = render(
      <QueryClientProvider client={client}>
        <Markdown id="f" text={text} />
      </QueryClientProvider>,
    );
    found.push(...problems(container).map((p) => `${p} from ${JSON.stringify(text)}`));
    unmount();
  }
  expect(found).toEqual([]);
  expect(Object.prototype).not.toHaveProperty('polluted');
});

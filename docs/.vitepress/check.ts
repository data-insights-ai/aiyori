// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The site's checks that need no build and no browser (make docs-check, in
// make lint): every link of every page leads somewhere (links.ts, as the
// build rewrites them) and to an anchor its target has (anchorLinks),
// every page is in a sidebar (nav.ts) and no page has a raw HTML tag
// outside code (rawTags). Run after internal/apidocs wrote the generated
// pages, which fails on an operation or MCP tool without description.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createMarkdownRenderer } from 'vitepress';
import { mounted, repositoryLinks } from './links.ts';
import { existsSync } from 'node:fs';
import { apiSidebar, pages, pagesMissingFrom, sidebars } from './nav.ts';

type Token = ReturnType<Awaited<ReturnType<typeof createMarkdownRenderer>>['parse']>[number];

const docs = fileURLToPath(new URL('..', import.meta.url));
const problems: string[] = [];

const missing = pagesMissingFrom(docs, [...Object.values(sidebars()), apiSidebar(docs)]);
for (const page of missing) problems.push(`${page}: missing from the navigation (docs/.vitepress/nav.ts)`);

// A tag starts with a letter; the entities VitePress's own plugins add
// (an anchor's &ZeroWidthSpace;) are no tag.
const tag = /^\s*<\/?([A-Za-z][\w-]*)/;

// What a page may write as HTML: a collapsible section, and the Vue
// components the site registers (VitePress's Content and ClientOnly, the
// default theme's Badge; theme/index.ts adds none).
const allowedTags = new Set(['details', 'summary', 'Content', 'ClientOnly', 'Badge']);

/** The raw HTML of a page outside code but allowedTags: VitePress hands
 * it to Vue as markup, so a word in angle brackets such as <sender> breaks
 * the build. A page writes it in backticks or escapes the bracket (\<);
 * docs/README.md states the rule. */
function rawTags(page: string, tokens: Token[], line = 0): string[] {
  const found: string[] = [];
  for (const token of tokens) {
    const at = token.map ? token.map[0] + 1 : line;
    const name = tag.exec(token.content)?.[1];
    if ((token.type === 'html_block' || token.type === 'html_inline') && name && !allowedTags.has(name)) {
      found.push(`${page}:${at}: raw HTML ${token.content.trim().split('\n')[0]} outside code; write it in backticks or as \\<`);
    }
    if (token.children) found.push(...rawTags(page, token.children, at));
  }
  return found;
}

/** The ids of a page's headings, as the anchor rule and `{#id}` set them. */
function anchors(tokens: Token[]): string[] {
  return tokens.flatMap((t) => (t.type === 'heading_open' && t.attrGet('id') ? [t.attrGet('id') ?? ''] : []));
}

/** The links of a page that name an anchor on a page of the site: a
 * relative link with a fragment, as links.ts left it, and a bare
 * fragment, which names one on the page itself. */
function anchorLinks(page: string, tokens: Token[]): { target: string; id: string }[] {
  return tokens
    .flatMap((t) => [...(t.children ?? []), t])
    .flatMap((t) => (t.type === 'link_open' ? [t.attrGet('href') ?? ''] : []))
    .filter((href) => href.includes('#') && !/^[a-z][a-z0-9+.-]*:/i.test(href) && !href.startsWith('/'))
    .map((href) => {
      const [path = '', id = ''] = href.split('#', 2);
      // links.ts writes a folder's README.md as its index.md.
      const target = path === '' ? page : join(dirname(page), path).replace(/(^|\/)index\.md$/, '$1README.md');
      const existing = existsSync(join(docs, target)) ? target : target.replace(/README\.md$/, 'index.md');
      return { target: existing, id: decodeURIComponent(id) };
    });
}

// Parsing runs the link rule; highlighting is left out, it needs no check.
const md = await createMarkdownRenderer(docs, {
  highlight: (code) => code,
  config: (renderer) => repositoryLinks(renderer, { docs, mounted }),
});
const files = pages(docs);
const ids = new Map<string, Set<string>>();
const linked: { page: string; target: string; id: string }[] = [];
for (const page of files) {
  const path = join(docs, page);
  try {
    const tokens = md.parse(readFileSync(path, 'utf8'), { path, relativePath: page });
    problems.push(...rawTags(page, tokens));
    ids.set(page, new Set(anchors(tokens)));
    linked.push(...anchorLinks(page, tokens).map((l) => ({ page, ...l })));
  } catch (error) {
    problems.push(error instanceof Error ? error.message : String(error));
  }
}
// A page that shows a file from outside docs/ (links.ts, mounted) has that
// file's headings: a link may name one of them.
for (const [file, page] of Object.entries(mounted)) {
  const path = join(docs, '..', file);
  const tokens = md.parse(readFileSync(path, 'utf8'), { path, relativePath: page });
  for (const id of anchors(tokens)) ids.get(page)?.add(id);
}
// An operation of the API reference is a section of its tag's page, an
// MCP tool one of the tools' page: a link to one leads to its anchor.
for (const { page, target, id } of linked) {
  if (!ids.get(target)?.has(id)) problems.push(`${page}: no anchor #${id} on ${target}`);
}

if (problems.length > 0) {
  console.error(problems.join('\n'));
  process.exit(1);
}
console.log(`docs: ${files.length} pages, every link and anchor leads somewhere, every page is in the navigation and none has raw HTML`);

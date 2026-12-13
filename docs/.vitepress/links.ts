// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// Relative links on the site. The pages are the repository's own Markdown,
// which also reads well on GitHub, so they link to files outside docs/ by
// their path. Such a link goes to the file on GitHub, or to the page that
// shows it on the site (mounted); a link to a file that does not exist
// fails the build, inside docs/ and out.
import { existsSync, statSync } from 'node:fs';
import { dirname, relative, resolve } from 'node:path';
import type { MarkdownRenderer } from 'vitepress';

export const repository = 'https://github.com/data-insights-ai/aiyori';

/** Files outside docs/ that a page shows, by path in the repository. */
export const mounted: Record<string, string> = {
  'deploy/OPERATIONS.md': 'how-to/operate-a-compose-host.md',
  'CHANGELOG.md': 'reference/changelog.md',
};

interface Options {
  /** The docs directory. */
  docs: string;
  /** Files outside docs/ that a page shows, by path in the repository. */
  mounted: Record<string, string>;
}

interface Env {
  path?: string;
}

export function repositoryLinks(md: MarkdownRenderer, options: Options): void {
  const root = resolve(options.docs, '..');
  md.core.ruler.push('repository_links', (state) => {
    const page = (state.env as Env).path;
    if (!page) return;
    for (const block of state.tokens) {
      for (const token of block.children ?? []) {
        const href = token.type === 'link_open' ? token.attrGet('href') : null;
        if (href && isRelative(href)) token.attrSet('href', rewrite({ href, page, root, ...options }));
      }
    }
  });
}

function isRelative(href: string): boolean {
  return !/^[a-z][a-z0-9+.-]*:/i.test(href) && !href.startsWith('#') && !href.startsWith('/');
}

function rewrite(link: Options & { href: string; page: string; root: string }): string {
  const [path = '', hash] = link.href.split('#', 2);
  const target = resolve(linkBase(link), decodeURIComponent(path));
  const fragment = hash === undefined ? '' : `#${hash}`;
  const fromRepo = relative(link.root, target);
  if (!existsSync(target) || fromRepo.startsWith('..')) {
    throw new Error(`${relative(link.root, link.page)}: broken link ${link.href}`);
  }
  const shown = link.mounted[fromRepo];
  if (shown !== undefined) {
    return relative(dirname(link.page), resolve(link.docs, shown)) + fragment;
  }
  const fromDocs = relative(link.docs, target);
  if (!fromDocs.startsWith('..') && target.endsWith('.md')) {
    // README.md is the index of its folder (rewrites in config.mts).
    return relative(dirname(link.page), target).replace(/(^|\/)README\.md$/, '$1index.md') + fragment;
  }
  const kind = statSync(target).isDirectory() ? 'tree' : 'blob';
  return `${repository}/${kind}/main/${fromRepo}${fragment}`;
}

/** The folder a page's relative links start from: a page that shows a
 * file from outside docs/ holds that file's links, written from where the
 * file lives (CHANGELOG.md links docs/… from the root). */
function linkBase(link: Options & { page: string; root: string }): string {
  const source = Object.keys(link.mounted).find((file) => resolve(link.docs, link.mounted[file] ?? '') === link.page);
  return dirname(source === undefined ? link.page : resolve(link.root, source));
}

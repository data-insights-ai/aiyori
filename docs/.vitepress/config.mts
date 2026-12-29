// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The documentation site (make docs): the pages of docs/, the API and MCP
// reference that internal/apidocs generates into docs/reference,
// deploy/OPERATIONS.md and CHANGELOG.md, all in English.
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitepress';
import { mounted, repository, repositoryLinks } from './links.ts';
import { apiSidebar, sidebars } from './nav.ts';

const docs = fileURLToPath(new URL('..', import.meta.url));
const api = apiSidebar(docs);
const sidebar = sidebars();

export default defineConfig({
  title: 'Aiyori',
  description: 'Team chat in which AI assistants take part the way people do.',
  lang: 'en',
  // Every instance serves its own version of the site here, from the web
  // image (deploy/web/Caddyfile).
  base: '/docs/',
  // The page data goes into a script file instead of an inline script, so
  // the inline scripts left are the theme's fixed ones, which the site's
  // Content-Security-Policy allows by hash (.vitepress/csp.ts).
  metaChunk: true,
  cleanUrls: true,
  // A tutorial links the local stack; every other dead link fails the build.
  ignoreDeadLinks: 'localhostLinks',
  lastUpdated: false,
  // README.md is a folder's index on GitHub and on the site.
  rewrites: { 'README.md': 'index.md', ':dir/README.md': ':dir/index.md' },
  markdown: {
    // The default themes' comments and some tokens fall below 4.5:1.
    theme: { light: 'github-light-high-contrast', dark: 'github-dark-high-contrast' },
    config: (md) => {
      repositoryLinks(md, { docs, mounted });
      // Double braces in inline code are text, not a template of Vue, as in
      // a code block.
      md.core.ruler.push('inline-code-is-text', ({ tokens }) => {
        for (const token of tokens.flatMap(({ children }) => children ?? []))
          if (token.type === 'code_inline') token.attrSet('v-pre', '');
      });
    },
  },
  themeConfig: {
    search: { provider: 'local' },
    outline: { level: [2, 3] },
    nav: [
      { text: 'Use', link: '/how-to/use/get-started', activeMatch: '^/how-to/use/' },
      { text: 'Administer', link: '/how-to/administer/set-up', activeMatch: '^/how-to/administer/' },
      {
        text: 'Develop',
        items: [
          { text: 'Evaluate and audit', link: '/explanation/product' },
          { text: 'Operate', link: '/tutorials/run-locally' },
          { text: 'Build on the API', link: '/how-to/build-an-agent' },
          { text: 'Contribute', link: '/explanation/architecture' },
        ],
      },
      { text: 'GitHub', link: repository },
    ],
    // The handbook and the API reference (internal/apidocs) have a
    // sidebar of their own; the pages for operators, agent developers
    // and contributors, the MCP tools among them, share the rest.
    sidebar: {
      '/how-to/use/': sidebar.handbook,
      '/how-to/administer/': sidebar.handbook,
      '/reference/api/': api,
      '/': sidebar.develop,
    },
  },
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The pages of the built site meet WCAG 2.2 AA as far as axe can tell, in
// the light and the dark theme. Every written page is checked. The
// generated API reference has a page per tag from one template
// (internal/apidocs), so two of them stand for the rest and keep make
// docs quick.
import AxeBuilder from '@axe-core/playwright';
import { expect, test } from '@playwright/test';
import { readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const dist = fileURLToPath(new URL('dist', import.meta.url));
// The path the site is built for (config.mts), which the preview serves it at.
const base = '/docs/';

const all = readdirSync(dist, { recursive: true, encoding: 'utf8' })
  .filter((f) => f.endsWith('.html') && f !== '404.html')
  .map((f) => `/${f.replace(/\.html$/, '').replace(/(^|\/)index$/, '$1')}`)
  .sort();

/** The template a generated page comes from, or null for a written page. */
function template(route: string): string | null {
  const generated = /^\/reference\/(api|mcp)\/(.*)$/.exec(route);
  if (!generated) return null;
  const rest = generated[2] ?? '';
  return rest === '' || rest === 'schemas' ? route : 'tag';
}

const seen = new Map<string, number>();
const routes = all.filter((route) => {
  const t = template(route);
  if (t === null) return true;
  seen.set(t, (seen.get(t) ?? 0) + 1);
  return (seen.get(t) ?? 0) <= 2;
});

for (const theme of ['light', 'dark'] as const) {
  test.describe(theme, () => {
    test.use({ colorScheme: theme });
    for (const route of routes) {
      test(route, async ({ page }) => {
        // The schemas page holds every schema of the contract; axe needs
        // longer than 30 s for it on a CI runner.
        if (route.endsWith('/schemas')) test.slow();
        // As in web/e2e: no transitions, so axe measures the final colours.
        await page.emulateMedia({ reducedMotion: 'reduce' });
        const response = await page.goto(base + route.slice(1));
        expect(response?.ok()).toBe(true);
        const results = await new AxeBuilder({ page })
          .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
          .analyze();
        expect(results.violations.map((v) => ({ id: v.id, nodes: v.nodes.map((n) => n.target.join(' ')) }))).toEqual([]);
      });
    }
  });
}

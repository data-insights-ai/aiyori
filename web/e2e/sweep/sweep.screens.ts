// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { mkdirSync, readFileSync, writeFileSync } from 'node:fs';

import { type Ids, type Screen, screens } from './screens';

// The screenshot sweep (`pnpm sweep`): every screen of screens.ts at four
// widths, in the project's theme, in German, on the mocks seeded large, at
// a fixed time. Each shot is checked for sideways scrolling, content wider
// than the window and axe findings; the shots and one sheet per screen
// (the four widths side by side, for reading them at once) land in
// screenshots/, which git ignores, for looking at (the visual check,
// docs/explanation/frontend.md).

const widths = [
  { width: 1440, height: 900 },
  { width: 1024, height: 768 },
  { width: 768, height: 1024 },
  { width: 390, height: 844 },
];
const out = new URL('../../screenshots/', import.meta.url).pathname;
/** The time every screen is shot at, so a relative time, a day's
 * separator or a date shows the same in every run. */
const shotAt = new Date('2026-11-27T11:00:00Z');

/** The mock's session survives a load (src/mocks/nextLoad.ts), so each
 * screen opens by its URL already signed in. */
async function signIn(page: Page) {
  await page.addInitScript(() => {
    sessionStorage.setItem('aiyori.mock.session', JSON.stringify({ signedIn: true }));
  });
}

async function readIds(page: Page): Promise<Ids> {
  return page.evaluate(async () => {
    const get = async <T>(path: string) => (await (await fetch(`/api/v1${path}`)).json()) as T;
    type Named = { id: string; name?: string };
    const { items } = await get<{ items: Named[] }>('/channels?limit=200');
    const named = (n: string) => items.find((c) => c.name === n)?.id ?? '';
    const engineering = named('engineering');
    const messages = await get<{ items: { id: string; replyCount: number }[] }>(
      `/channels/${engineering}/messages?limit=50`,
    );
    return {
      general: named('general'),
      engineering,
      company: named('company-wide'),
      agents: named('agents-at-work'),
      polls: named('team-polls'),
      releaseRoot: messages.items.find((m) => m.replyCount > 2)?.id ?? '',
      bob: '0193a5d0-0000-7000-8000-000000000002',
    };
  });
}

/** What the eye might miss: sideways scrolling, and visible elements that
 * reach past the window's edge. */
async function overflow(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const root = document.documentElement;
    const found: string[] = [];
    if (root.scrollWidth > root.clientWidth + 1)
      found.push(
        `page scrolls sideways (${String(root.scrollWidth)} > ${String(root.clientWidth)})`,
      );
    for (const el of document.querySelectorAll<HTMLElement>('body *')) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 || r.right <= root.clientWidth + 1) continue;
      // Inside a frame that scrolls or clips it is that frame's matter.
      let clipped = false;
      for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
        const o = getComputedStyle(p).overflowX;
        if (o !== 'visible') clipped = true;
      }
      if (!clipped) found.push(`past the edge: ${el.tagName.toLowerCase()}.${el.className}`);
    }
    return found.slice(0, 10);
  });
}

async function axe(page: Page): Promise<string[]> {
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze();
  return results.violations.map(
    (v) => `axe ${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`,
  );
}

// A shot and axe see the final state: the parts that load later (the
// message editor, the Markdown renderer, images) are in, the fonts are
// there, nothing is busy, and animations have ended.
async function settle(page: Page) {
  await page.waitForLoadState('networkidle');
  await page.waitForFunction(
    () =>
      document.fonts.status === 'loaded' &&
      document.querySelector('[aria-busy="true"], .md-plain') === null &&
      [...document.images].every((i) => i.complete) &&
      document.getAnimations().every((a) => a.playState !== 'running'),
  );
}

async function sheet(page: Page, name: string, files: string[]) {
  const sheetPage = await page.context().newPage();
  // Each shot at half its width, tops aligned, so the widths compare.
  const imgs = files
    .map(
      (f, i) =>
        `<img src="data:image/png;base64,${readFileSync(f).toString('base64')}" style="width:${String((widths[i]?.width ?? 0) / 2)}px;margin:4px">`,
    )
    .join('');
  await sheetPage.setContent(
    `<body style="margin:0;background:#888;display:inline-flex;align-items:flex-start">${imgs}</body>`,
  );
  await sheetPage.waitForFunction(() =>
    [...document.images].every((i) => i.complete && i.naturalWidth > 0),
  );
  await sheetPage.screenshot({ path: `${out}sheets/${name}.png`, fullPage: true });
  await sheetPage.close();
}

async function shoot(page: Page, screen: Screen, theme: string) {
  const issues: string[] = [];
  const files: string[] = [];
  for (const size of widths) {
    await page.setViewportSize(size);
    await settle(page);
    if (screen.shown) {
      await screen.shown(page);
      await settle(page);
    }
    const file = `${out}${theme}/${screen.name}-${String(size.width)}.png`;
    await page.screenshot({ path: file, fullPage: true });
    files.push(file);
    for (const issue of [...(await overflow(page)), ...(await axe(page))])
      issues.push(`${String(size.width)}px ${issue}`);
  }
  await sheet(page, `${theme}-${screen.name}`, files);
  return issues;
}

let ids: Ids | undefined;

for (const screen of screens) {
  test(screen.name, async ({ page }, info) => {
    const theme = info.project.name;
    mkdirSync(`${out}${theme}`, { recursive: true });
    mkdirSync(`${out}sheets`, { recursive: true });
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.clock.setFixedTime(shotAt);
    await page.setViewportSize({ width: 1440, height: 900 });
    if (!screen.signedOut) await signIn(page);
    if (!screen.signedOut && !ids) {
      await page.goto('/');
      await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
      ids = await readIds(page);
    }
    await page.goto(screen.path(ids ?? ({} as Ids)));
    if (screen.ready) await screen.ready(page);
    else await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    if (screen.open) {
      // What opens the dialog acts on a page that no longer moves.
      await settle(page);
      await screen.open(page);
      if (screen.name.startsWith('dialog-'))
        await expect(page.getByRole('dialog').last()).toBeVisible();
    }
    const issues = await shoot(page, screen, theme);
    writeFileSync(`${out}${theme}/${screen.name}.json`, JSON.stringify(issues, null, 2));
    expect(issues).toEqual([]);
  });
}

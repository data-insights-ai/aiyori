// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import AxeBuilder from '@axe-core/playwright';
import { expect, type Page } from '@playwright/test';

/** Runs axe on the page as it stands once it is still: every rule of WCAG
 * 2.2 AA, no violation allowed. */
export async function expectAccessible(page: Page) {
  // A dialog that is still fading in would be measured at part opacity; with
  // reduced motion the design system drops its transitions, so axe sees the
  // final colours at once.
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await feedsSettled(page);
  const results = await new AxeBuilder({ page })
    .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
    .analyze();
  expect(results.violations).toEqual([]);
}

/** Waits until no message of a feed has changed its size for three
 * frames. The feed measures a row in the frame after it resized
 * (useMessageFeed), so for that frame a grown row lies over the next one,
 * and axe would measure a target its neighbour covers. */
async function feedsSettled(page: Page) {
  await page.evaluate(
    () =>
      new Promise<void>((settled) => {
        let still = 0;
        const rows = new ResizeObserver(() => {
          still = 0;
        });
        for (const row of document.querySelectorAll('[role=feed] article')) rows.observe(row);
        const frame = () => {
          still += 1;
          if (still < 3) {
            requestAnimationFrame(frame);
            return;
          }
          rows.disconnect();
          settled();
        };
        requestAnimationFrame(frame);
      }),
  );
}

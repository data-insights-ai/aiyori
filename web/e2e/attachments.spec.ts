// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Locator, Page } from '@playwright/test';

import { expect, test } from './test';
import { composerTool, send } from './chat';

import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

/** A viewer is accessible once open, closes on Escape and gives the focus
 * back to what opened it. */
async function accessibleThenClosed(page: Page, dialog: Locator, opener: Locator) {
  // Axe reads colours mid-fade otherwise: let the dialog finish opening.
  // allSettled: an animation cancelled on the way (a new one replaced it)
  // rejects its finished, and the wait is over for it all the same.
  await page.evaluate(() => Promise.allSettled(document.getAnimations().map((a) => a.finished)));
  await expectAccessible(page);
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(opener).toBeFocused();
}

// A 1×1 PNG, so the preview really renders.
const pixel = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

test('a person attaches an image and a file, by button and by dropping', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);

  const chooser = page.waitForEvent('filechooser');
  await composerTool(page, page, 'Attach files');
  await (await chooser).setFiles({ name: 'pixel.png', mimeType: 'image/png', buffer: pixel });
  const pending = page.getByRole('list', { name: 'Files for this message' });
  await expect(pending.getByText('ready')).toBeVisible();

  // Dropping a file onto the composer does the same as choosing it.
  const composer = page.getByLabel('Message #general');
  const dropped = await page.evaluateHandle(() => {
    const data = new DataTransfer();
    data.items.add(new File(['quarterly numbers'], 'report.txt', { type: 'text/plain' }));
    return data;
  });
  await composer.dispatchEvent('drop', { dataTransfer: dropped });
  await expect(pending.getByText('ready')).toHaveCount(2);
  await expectAccessible(page);

  await composer.fill('The numbers');
  await send(page, composer);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('link', { name: /report\.txt/ })).toBeVisible();
  const enlarge = messages.getByRole('button', { name: 'Show pixel.png larger' });
  await expect(enlarge).toBeVisible();
  await expectAccessible(page);

  await enlarge.click();
  const lightbox = page.getByRole('dialog', { name: 'pixel.png' });
  await expect(lightbox.getByRole('img', { name: 'pixel.png' })).toBeVisible();
  await accessibleThenClosed(page, lightbox, enlarge);
});

/** #engineering once its Markdown is rendered (one renderer for all
 * messages): until the renderer has loaded, the release message shows its
 * text as written, taller, so a press under it lands where its target was
 * (Markdown.tsx). */
async function releaseRendered(page: Page) {
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('link', { name: 'operations guide' }).first()).toBeVisible();
  return messages;
}

test('a PDF is read in the app, page by page, and still downloads', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const messages = await releaseRendered(page);
  const name = 'release-checklist-v0.4.pdf';
  const view = messages.getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ });
  await expect(messages.getByRole('link', { name: `Download ${name}` })).toHaveAttribute(
    'download',
    name,
  );

  await view.click();
  const viewer = page.getByRole('dialog', { name });
  const firstPage = viewer.getByRole('img', { name: `${name}, page 1` });
  await expect(firstPage).toBeVisible();
  // pdf.js drew the page: the canvas holds pixels.
  expect(await firstPage.evaluate((canvas: HTMLCanvasElement) => canvas.width)).toBeGreaterThan(0);
  await expect(viewer.getByText('Page 1 of 3')).toBeVisible();
  await page.keyboard.press('ArrowRight');
  await expect(viewer.getByRole('img', { name: `${name}, page 2` })).toBeVisible();
  await expect(viewer.getByText('Page 2 of 3')).toBeVisible();
  await expect(viewer.getByRole('link', { name: 'Download' })).toHaveAttribute('download', name);
  await accessibleThenClosed(page, viewer, view);
});

/** Opens the release thread of the conversation on screen and attaches
 * file to its reply. */
async function attachInThread(
  page: Page,
  file: { name: string; mimeType: string; buffer: Buffer },
): Promise<Locator> {
  await releaseRendered(page);
  await page.getByRole('button', { name: '4 replies' }).click();
  const thread = page.getByRole('region', { name: 'Thread' });
  const chooser = page.waitForEvent('filechooser');
  await composerTool(page, thread, 'Attach files');
  await (await chooser).setFiles(file);
  return thread;
}

test('a reply in a thread carries a file', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('button', { name: 'Show build-times.png larger' })).toBeVisible();
  await expect(
    messages.getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ }),
  ).toBeVisible();
  const thread = await attachInThread(page, {
    name: 'build.log',
    mimeType: 'text/plain',
    buffer: Buffer.from('ok'),
  });
  await expect(
    thread.getByRole('list', { name: 'Files for this message' }).getByText('ready'),
  ).toBeVisible();
  await send(page, thread.getByLabel('Message the thread'));
  await expect(
    thread.getByRole('feed', { name: 'Replies' }).getByRole('link', { name: /build\.log/ }),
  ).toBeVisible();
  await expectAccessible(page);
});

test('a file with a long name in a narrow thread shortens its name, its × in reach', async ({
  page,
}) => {
  await page.setViewportSize({ width: 360, height: 780 });
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const name = 'Screenshot_20261204-163939_Chrome.png';
  const thread = await attachInThread(page, { name, mimeType: 'image/png', buffer: pixel });
  const remove = thread.getByRole('button', { name: `Remove ${name}` });
  await expect(remove).toBeVisible();
  const pane = await thread.boundingBox();
  const box = await remove.boundingBox();
  expect(box && pane && box.x + box.width).toBeLessThanOrEqual((pane?.x ?? 0) + (pane?.width ?? 0));
  await remove.click();
  await expect(thread.getByRole('list', { name: 'Files for this message' })).toBeHidden();
});

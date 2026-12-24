// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The app under the Content-Security-Policy and Trusted Types it is served
// with (deploy/web/Caddyfile): a build on its mocks, which `vite preview`
// serves under that policy (the `policy` project in playwright.config.ts).
// What the policy refuses, the page logs and the test fails on (test.ts):
// each part that reaches a sink or starts a worker runs here once.
import type { Locator, Page } from '@playwright/test';

import { expect, test } from './test';
import { send, sendFile } from './chat';
import { allowEncryptedChannels, createEncryptedChannel, setUpKeys, tinyPdf } from './encrypted';
import { conversations, openConversation, signedOut, signOut } from './navigation';
import { join } from './passkeys';

// A 1×1 PNG, so the viewer really draws it.
const pixel = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==',
  'base64',
);

/** Pastes into the focused field as the browser does from the clipboard,
 * with its data by type: the editor parses either (a Trusted Types
 * sink), HTML alone with ProseMirror's clipboard, plain text as Markdown. */
async function paste(page: Page, types: Record<string, string>) {
  await page.evaluate((pasted) => {
    const data = new DataTransfer();
    for (const [type, value] of Object.entries(pasted)) data.setData(type, value);
    document.activeElement?.dispatchEvent(
      new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }),
    );
  }, types);
}

/** The first page of the PDF open in the viewer name, once pdf.js read it
 * in its worker and drew it. */
async function drawnPage(page: Page, name: string): Promise<Locator> {
  const first = page.getByRole('dialog', { name }).getByRole('img', { name: `${name}, page 1` });
  await expect(first).toBeVisible();
  expect(await first.evaluate((canvas: HTMLCanvasElement) => canvas.width)).toBeGreaterThan(0);
  return first;
}

test('writing, pasting, Markdown, code and the viewers run under the served policy', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByRole('textbox', { name: 'Message #general' });
  await composer.click();
  await paste(page, { 'text/html': '<p>pasted <strong>bold</strong> words</p>' });
  await expect(composer.locator('strong')).toHaveText('bold');
  await paste(page, { 'text/plain': ' and *slanted* ones' });
  await expect(composer.locator('em')).toHaveText('slanted');
  await send(page, composer);
  const messages = page.getByRole('feed', { name: 'Messages' });
  // The Markdown sent renders: the message shows both as such.
  await expect(messages.locator('strong', { hasText: 'bold' })).toBeVisible();
  await expect(messages.locator('em', { hasText: 'slanted' })).toBeVisible();
  await expect(composer).toHaveText('');

  await composer.pressSequentially('```go ');
  await composer.pressSequentially('func main() {}');
  await expect(composer.locator('pre')).toHaveText('func main() {}');
  // Enter in a code block adds a line: the button sends.
  await page.getByRole('button', { name: 'Send', exact: true }).click();
  const block = page.getByRole('region', { name: 'Code in go' });
  await expect(block.locator('.hljs-keyword').first()).toHaveText('func');

  await sendFile(page, composer, { name: 'pixel.png', mimeType: 'image/png', buffer: pixel }, '');
  await messages.getByRole('button', { name: 'Show pixel.png larger' }).click();
  const image = page.getByRole('dialog', { name: 'pixel.png' }).getByRole('img', {
    name: 'pixel.png',
  });
  await expect
    .poll(() => image.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth))
    .toBe(1);
  await page.keyboard.press('Escape');

  await openConversation(page, /^engineering/);
  await page
    .getByRole('feed', { name: 'Messages' })
    .getByRole('button', { name: /^release-checklist-v0\.4\.pdf/ })
    .click();
  await drawnPage(page, 'release-checklist-v0.4.pdf');
});

test('an encrypted channel runs its crypto worker under the served policy', async ({ page }) => {
  await join(page, 'Ada');
  await conversations(page);
  await allowEncryptedChannels(page);
  await setUpKeys(page);
  const composer = await createEncryptedChannel(page, 'vault');
  const file = { name: 'plan.pdf', mimeType: 'application/pdf', buffer: tinyPdf };
  await sendFile(page, composer, file, 'the plan');
  const list = page.getByRole('feed', { name: 'Messages' });
  await expect(list.getByText('the plan', { exact: true })).toBeVisible();
  await expect(page.getByRole('alert')).toHaveCount(0);
  // The viewer reads the bytes this device decrypted.
  await list.getByRole('button', { name: 'View plan.pdf' }).click();
  await drawnPage(page, 'plan.pdf');
});

test.describe('an AI tool connecting', () => {
  // Signed out, the app asks who is signed in and hears 401.
  test.use({ failingRequests: [signedOut] });

  test('signing in, the consent page and the way back to the tool run under the served policy', async ({
    page,
  }) => {
    const back = 'https://desk.example.org/back';
    // The tool's own page, where the consent page sends the browser.
    await page.route(`${back}?*`, (route) =>
      route.fulfill({ contentType: 'text/html', body: '<title>Desk</title>' }),
    );
    await join(page, 'Ada');
    await conversations(page);
    await signOut(page, 'Ada');
    const query = new URLSearchParams({
      response_type: 'code',
      client_id: 'desk',
      redirect_uri: back,
      code_challenge: 'challenge',
      code_challenge_method: 'S256',
      state: 'a+b c',
    }).toString();
    // The authorization endpoint, signed out: sign-in first, then back
    // to it with its query as it came (location.replace).
    await page.goto(`/connect?${query}`);
    await expect(page).toHaveURL(/\/sign-in$/);
    await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
    await expect(page.getByRole('heading', { name: 'Connect an AI tool' })).toBeVisible();
    await expect(page).toHaveURL(/\/connect\/[0-9a-f-]{36}$/);
    const tool = page.getByRole('region', { name: 'The tool' });
    await expect(tool.getByText('Desk Assistant')).toBeVisible();
    await expect(
      page.getByRole('group', { name: 'Channels and messages' }).getByRole('radio', {
        name: 'Read and change',
      }),
    ).toBeChecked();
    await page.getByRole('button', { name: 'Connect' }).click();
    // Leaving the app (leaveFor) for the tool, with the code.
    await expect(page).toHaveURL(`${back}?code=mockcode&state=st`);
  });
});

// The dev server loads every style; a build only those of the modules the
// app imports. Without the design system's frame a desk's page lost its
// gutters and a conversation its height.
test('the built app has the frame of a desk and of a phone', async ({ page }) => {
  const main = page.getByRole('main');
  const gutter = () => main.evaluate((el) => getComputedStyle(el).paddingInlineStart);
  const desk = page.viewportSize() ?? { width: 1280, height: 720 };
  await join(page, 'Ada');
  await conversations(page);
  expect(parseFloat(await gutter())).toBeGreaterThan(0);
  await openConversation(page, /^general/);
  await expect(page.getByRole('textbox', { name: 'Message #general' })).toBeInViewport();
  const box = await main.boundingBox();
  expect(Math.abs((box?.y ?? 0) + (box?.height ?? 0) - desk.height)).toBeLessThanOrEqual(1);

  // A phone's conversation is the whole screen, without the tab bar.
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.getByRole('button', { name: 'Show or hide the navigation' })).toBeHidden();
  await expect(page.getByRole('navigation', { name: 'Sections of the app' })).toBeHidden();
  expect(await gutter()).toBe('0px');
  expect(await main.boundingBox()).toEqual({ x: 0, y: 0, width: 390, height: 844 });
});

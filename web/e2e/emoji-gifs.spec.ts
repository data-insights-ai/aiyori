// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expect, test } from './test';
import { formatting, messageButton, openPicker, send } from './chat';

import { openConversation, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

/** A 1×1 PNG, the uploaded emoji. */
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
);

/** A 1×1 GIF of two frames that loops, the uploaded animated emoji. */
const animatedGif = Buffer.from(
  'R0lGODlhAQABAAAAACH/C05FVFNDQVBFMi4wAwEAAAAh+QQAMgAAACwAAAAAAQABAIAAAAD///8CAkQBACH5BAAyAAAALAAAAAABAAEAgAAAAP///wICTAEAOw==',
  'base64',
);

/** Picks the emoji's image with the file chooser its button opens. */
async function chooseImage(page: Page, file: { name: string; mimeType: string; buffer: Buffer }) {
  const chooser = page.waitForEvent('filechooser');
  await page.getByRole('button', { name: /^Choose an image/ }).click();
  await (await chooser).setFiles(file);
}

test('a member adds a custom emoji and uses it in a message and as a reaction', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Custom emoji');
  await expect(page.getByText(':shipit:', { exact: true })).toBeVisible();
  await expectAccessible(page);

  await page.getByRole('button', { name: 'Add an emoji' }).click();
  await page.getByRole('textbox', { name: 'Name' }).fill('party');
  await chooseImage(page, { name: 'party.png', mimeType: 'image/png', buffer: png });
  await page.getByRole('button', { name: 'Add emoji' }).click();
  await expect(page.getByRole('button', { name: 'Delete :party:' })).toBeVisible();
  await expectAccessible(page);

  await page.getByRole('button', { name: 'Add an emoji' }).click();
  await page.getByRole('textbox', { name: 'Name' }).fill('dance');
  await chooseImage(page, { name: 'dance.gif', mimeType: 'image/gif', buffer: animatedGif });
  await page.getByRole('button', { name: 'Add emoji' }).click();
  await expect(page.getByRole('button', { name: 'Delete :dance:' })).toBeVisible();

  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await composer.fill('Ready :party:');
  await send(page, composer);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await expect(feed.getByRole('img', { name: ':party:' })).toBeVisible();

  // The animated one shows its first frame; it plays while hovered, unless
  // the reader asks for reduced motion (as join sets for axe).
  await composer.fill('Moving :dance:');
  await send(page, composer);
  const dance = feed.getByRole('img', { name: ':dance:' });
  await expect(dance).toHaveAttribute('src', /still=true/);
  await dance.hover();
  await expect(dance).toHaveAttribute('src', /still=true/);
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await expect(dance).not.toHaveAttribute('src', /still=true/);
  await page.emulateMedia({ reducedMotion: 'reduce' });

  const message = feed.getByRole('article').filter({ hasText: 'Ready' }).last();
  await messageButton(page, message, 'Add a reaction');
  await expectAccessible(page);
  await page
    .getByRole('group', { name: 'Custom' })
    .getByRole('button', { name: ':party:' })
    .click();
  await expect(
    message.getByRole('button', { name: '1 person reacted with :party:' }),
  ).toBeVisible();
  await expectAccessible(page);
});

test('an admin turns on GIF search, and a GIF chosen with /gif is sent with Send and loads from Aiyori', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'GIF search');
  const giphy = page.getByRole('region', { name: 'GIPHY' });
  await giphy.getByRole('button', { name: 'Edit' }).click();
  await giphy.getByLabel('GIPHY API key').fill('giphy-key-1234');
  await giphy.getByRole('checkbox', { name: 'Turn on GIF search' }).check();
  await giphy.getByRole('button', { name: 'Save GIF search' }).click();
  await expect(giphy.getByText('Stored')).toBeVisible();
  await expectAccessible(page);

  const requests: string[] = [];
  page.on('request', (r) => requests.push(r.url()));
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  const picker = await openPicker(page);
  await picker.getByRole('tab', { name: 'GIF' }).click();
  await expect(picker.getByRole('searchbox', { name: 'Search GIFs' })).toBeVisible();
  await expectAccessible(page);
  await page.keyboard.press('Escape');
  await composer.fill('/gif cat');
  await send(page, composer);
  const dialog = page.getByRole('dialog', { name: 'Choose a GIF' });
  await expect(dialog.getByRole('status')).toHaveText('2 GIFs found');
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Add the GIF “Dancing cat”' }).click();
  const chosen = page.getByRole('figure', { name: 'GIF for this message' });
  await expect(chosen.getByRole('img', { name: 'Dancing cat' })).toBeVisible();
  await expectAccessible(page);
  await composer.fill('look');
  await send(page, composer);
  await expect(chosen).toBeHidden();
  const feed = page.getByRole('feed', { name: 'Messages' });
  await expect(feed.getByRole('img', { name: 'Dancing cat' })).toBeVisible();
  await expectAccessible(page);
  // The browser asks Aiyori only, never the provider.
  expect(requests.filter((url) => !url.startsWith(new URL(page.url()).origin))).toEqual([]);
});

test('the composer completes :short codes, shows emoticons, formats a selection and offers emoji', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await composer.pressSequentially('ship it :tad');
  const list = page.getByRole('listbox', { name: 'Emoji' });
  await expect(list.getByRole('option').first()).toHaveText(/:tada:/);
  await expectAccessible(page);
  await composer.press('Enter');
  await expect(composer).toHaveText('ship it 🎉');
  await composer.pressSequentially(':+1: :)');
  await send(page, composer);
  const last = page.getByRole('feed', { name: 'Messages' }).getByRole('article').last();
  await expect(last.getByRole('img', { name: ':+1:' })).toHaveText('👍');
  await expect(last).toContainText('🙂');

  await composer.pressSequentially('done');
  const toolbar = await formatting(page, composer);
  for (const name of ['Bold', 'Numbered list', 'Quote', 'Code block'])
    await expect(toolbar.getByRole('button', { name })).toBeVisible();
  const picker = await openPicker(page);
  await picker.getByRole('searchbox', { name: 'Search emoji' }).fill('rocket');
  await picker.getByRole('searchbox', { name: 'Search emoji' }).press('Enter');
  await expect(composer).toHaveText('🚀');
  await send(page, composer);
  await page.keyboard.press('Enter');
  await expect(composer).toHaveText('');
  await expect(last).toContainText('🚀');
});

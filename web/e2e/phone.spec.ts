// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';

import { chooseSegment, conversations, openConversation, openNew, openTab } from './navigation';
import { openReleaseThread } from './chat';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The phone layout: the conversation list is the start page, a
// conversation fills the screen and its back button returns to the list;
// the You tab holds what the account menu holds at a desk; the composer
// is one row of "+", the text and Send. It runs in the
// phone project only (playwright.config.ts).

test('on a phone the list starts, a conversation fills the screen, back returns', async ({
  page,
}) => {
  await join(page, 'Ada');
  const list = await conversations(page);
  await expectAccessible(page);
  await list.getByRole('link', { name: /^engineering/ }).tap();
  await expect(
    page.getByRole('heading', { level: 1 }).getByRole('button', { name: '#engineering' }),
  ).toBeVisible();
  await expect(list).toBeHidden();
  await expectAccessible(page);
  await page.getByRole('link', { name: 'Back to the conversations' }).tap();
  await expect(list.getByRole('link', { name: /^engineering/ })).toBeVisible();
});

test('on a phone the You tab sets a status and the theme', async ({ page }) => {
  await join(page, 'Ada');
  await page
    .getByRole('navigation', { name: 'Sections of the app' })
    .getByRole('link', { name: 'You' })
    .tap();
  await expect(page.getByRole('heading', { name: 'You', level: 1 })).toBeVisible();
  await expectAccessible(page);
  await page
    .getByRole('main')
    .getByRole('button', { name: /^Set a status/ })
    .tap();
  const dialog = page.getByRole('dialog', { name: 'Your status' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await chooseSegment(page, page.getByRole('group', { name: 'Theme' }), 'Dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expectAccessible(page);
});

test('on a phone the composer is one pill: "+", the text, the picker and the action button; the text grows to six lines', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const field = page.getByRole('textbox', { name: 'Message #engineering' });
  const more = page.getByRole('button', { name: 'Add', exact: true });
  const picker = page.getByRole('button', { name: /^(Emoji and GIF|Insert an emoji)$/ });
  // Dictate where the browser recognises speech, else Send, greyed.
  const mic = page.getByRole('button', { name: /^(Dictate|Send)$/ });
  const [plus, one, smiley, action] = await Promise.all([
    more.boundingBox(),
    field.boundingBox(),
    picker.boundingBox(),
    mic.boundingBox(),
  ]);
  if (!plus || !one || !smiley || !action) throw new Error('the composer has no pill');
  expect(plus.x + plus.width).toBeLessThanOrEqual(one.x);
  expect(one.x + one.width).toBeLessThanOrEqual(smiley.x);
  expect(smiley.x + smiley.width).toBeLessThanOrEqual(action.x);

  // The text grows with its lines, up to six, then scrolls inside itself.
  await field.tap();
  await page.keyboard.type('one');
  for (const line of ['two', 'three']) {
    await page.keyboard.press('Enter');
    await page.keyboard.type(line);
  }
  await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeEnabled();
  const three = await field.boundingBox();
  expect(three?.height ?? 0).toBeGreaterThan(one.height * 1.5);
  for (let line = 4; line <= 9; line++) {
    await page.keyboard.press('Enter');
    await page.keyboard.type(String(line));
  }
  const nine = await field.boundingBox();
  expect(nine?.height ?? 0).toBeLessThan(one.height * 5);
  expect(await field.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);

  await more.tap();
  const sheet = page.getByRole('dialog', { name: 'Add', exact: true });
  for (const name of ['Attach files', 'Send later…', 'Priority…', 'Revise with agent…'])
    await expect(sheet.getByRole('button', { name })).toBeVisible();
  await expectAccessible(page);
  await sheet.getByRole('button', { name: 'Priority…' }).tap();
  await page.getByRole('menuitemradio', { name: 'Urgent' }).tap();
  await expect(sheet).toBeHidden();
  // A chip above the pill, with × to drop it.
  await expect(page.getByRole('button', { name: 'Remove the priority' })).toBeVisible();
  await expect(field).toBeFocused();
});

/** A finger's swipe from the left screen edge, as the Home Screen app's
 * back (swipeBack.ts); `system` also goes back first, as newer iOS does there
 * by its own gesture. */
async function swipeBack(page: Page, system: boolean) {
  const cdp = await page.context().newCDPSession(page);
  const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', x: number) =>
    cdp.send('Input.dispatchTouchEvent', {
      type,
      touchPoints: type === 'touchEnd' ? [] : [{ x, y: 400 }],
    });
  await touch('touchStart', 6);
  for (let x = 26; x <= 146; x += 20) await touch('touchMove', x);
  if (system)
    await page.evaluate(
      () =>
        new Promise((done) => {
          addEventListener('popstate', done, { once: true });
          history.back();
        }),
    );
  await touch('touchEnd', 146);
  await cdp.detach();
}

// The Home Screen app on an iPhone: its back is the app's own swipe, and
// on newer iOS the system's gesture as well. Either way one level a swipe.
for (const system of [false, true])
  test.describe(`in the Home Screen app, system gesture ${String(system)}`, () => {
    test.beforeEach(async ({ page }) => {
      await page.addInitScript(() => {
        Object.defineProperty(navigator, 'standalone', { value: true });
      });
    });

    test('each swipe back goes one level up: thread, channel, list', async ({ page }) => {
      await join(page, 'Ada');
      const list = page.getByRole('navigation', { name: 'Workspace' });
      const thread = await openReleaseThread(page);
      await expect(thread).toBeVisible();
      const channel = page
        .getByRole('heading', { level: 1 })
        .getByRole('button', { name: '#engineering' });
      await swipeBack(page, system);
      await expect(thread).toBeHidden();
      await expect(channel).toBeVisible();
      await swipeBack(page, system);
      await expect(list.getByRole('link', { name: /^engineering/ })).toBeVisible();
    });

    test('after a back arrow a swipe goes on up and does not reopen what the arrow closed', async ({
      page,
    }) => {
      await join(page, 'Ada');
      const list = page.getByRole('navigation', { name: 'Workspace' });
      const thread = await openReleaseThread(page);
      await thread.getByRole('button', { name: 'Back to #engineering' }).tap();
      await expect(thread).toBeHidden();
      await swipeBack(page, system);
      await expect(list.getByRole('link', { name: /^engineering/ })).toBeVisible();
      await expect(thread).toBeHidden();

      await openTab(page, 'Settings', 'Notifications');
      await page.getByRole('link', { name: 'All settings' }).tap();
      await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
      await swipeBack(page, system);
      await expect(page.getByRole('heading', { name: 'You', level: 1 })).toBeVisible();
    });

    test('a swipe back from a section of the settings returns to the settings', async ({
      page,
    }) => {
      await join(page, 'Ada');
      await openTab(page, 'Settings', 'Notifications');
      await swipeBack(page, system);
      await expect(page.getByRole('heading', { name: 'Settings', level: 1 })).toBeVisible();
      await expect(page.getByRole('region', { name: 'Notifications', exact: true })).toBeHidden();
    });
  });

test("the browser's back goes one level up: thread, channel, list", async ({ page }) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  await expect(thread).toBeVisible();
  await page.goBack();
  await expect(thread).toBeHidden();
  await expect(
    page.getByRole('heading', { level: 1 }).getByRole('button', { name: '#engineering' }),
  ).toBeVisible();
  await page.goBack();
  await expect(
    page.getByRole('navigation', { name: 'Workspace' }).getByRole('link', { name: /^engineering/ }),
  ).toBeVisible();
});

// Back from a thread showed the channel at its newest message, not where
// the reader had been: the channel was not displayed under the thread,
// which drops a scroll position.
test('back from a thread returns to the place in the channel the reader left', async ({ page }) => {
  await join(page, 'Ada');
  await page.evaluate(async (channel) => {
    for (let i = 0; i < 40; i++)
      await fetch(`/api/v1/channels/${channel}/messages`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ markdown: `Later ${String(i)}` }),
      });
  }, '0193a5d0-0000-7000-9000-000000000006');
  await openConversation(page, /^engineering/);
  const feed = page.getByRole('feed', { name: 'Messages' });
  const replies = feed.getByRole('button', { name: '4 replies' });
  await expect(feed.getByText('Later 39', { exact: true })).toBeInViewport();
  await feed.evaluate((el) => {
    el.scrollTop = 0;
  });
  await replies.scrollIntoViewIfNeeded();
  const before = await replies.boundingBox();
  await replies.tap();
  await expect(page.getByRole('region', { name: 'Thread' })).toBeVisible();
  // Under the thread the channel is out of reach, even a part that shows itself.
  await expect(page.locator('section.chat-main')).toHaveJSProperty('inert', true);
  await page.goBack();
  await expect(page.locator('section.chat-main')).toHaveJSProperty('inert', false);
  await expect(replies).toBeInViewport();
  await expect(feed.getByText('Later 39', { exact: true })).not.toBeInViewport();
  expect(Math.abs(((await replies.boundingBox())?.y ?? 0) - (before?.y ?? 0))).toBeLessThan(2);
});

// The frame of a desk replaced the phone's, and with it the page: a new
// key's secret, shown once, was gone for good.
test('a turned phone keeps the dialog with a new key, and the focus finds its way back', async ({
  page,
}) => {
  const upright = { width: 390, height: 844 };
  await page.setViewportSize(upright);
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'API keys');
  const form = await openNew(page, 'New key');
  await form.getByLabel('Name of the key').fill('agent');
  await form
    .getByLabel('Start from, then adjust each area')
    .selectOption({ label: 'Read my conversations' });
  const tabs = page.locator('.phone-tabs');
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(tabs).toHaveCount(0);
  await expect(form.getByLabel('Name of the key')).toHaveValue('agent');
  await form.getByRole('button', { name: 'Create key' }).click();
  const secret = page.getByRole('dialog').getByText(/_mocksecret$/);
  await expect(secret).toBeVisible();
  const shown = await secret.textContent();
  await page.setViewportSize(upright);
  await expect(tabs).toHaveCount(1);
  await expect(secret).toHaveText(shown ?? '');
  await page.setViewportSize({ width: 844, height: 390 });
  await expect(tabs).toHaveCount(0);
  await expect(secret).toHaveText(shown ?? '');
  await expectAccessible(page);
  await page.getByRole('dialog').getByRole('button', { name: 'Done' }).click();
  await expect(page.getByRole('button', { name: 'New key', exact: true })).toBeFocused();
  await expect(page.getByRole('main')).toHaveCount(1);
  await expectAccessible(page);
});

test('a new section begun in the drawer of a lying phone stays when it is turned upright', async ({
  page,
}) => {
  await page.setViewportSize({ width: 844, height: 390 });
  await join(page, 'Ada');
  await page.getByRole('button', { name: 'Show or hide the navigation' }).click();
  await page.getByRole('button', { name: 'New section' }).click();
  const dialog = page.getByRole('dialog', { name: 'New section' });
  await dialog.getByLabel('Name').fill('Clients');
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(page.locator('.phone-tabs')).toHaveCount(1);
  await expect(dialog.getByLabel('Name')).toHaveValue('Clients');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByRole('group', { name: 'Clients' })).toBeVisible();
});

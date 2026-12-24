// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Ids, Screen } from './screen';
import { german as de } from './texts';

const channel = (ids: Ids) => `/channels/${ids.engineering}`;
const ready = async (page: Page) => {
  await expect(
    page
      .getByRole('feed', { name: de('Messages') })
      .getByRole('article')
      .first(),
  ).toBeVisible();
};

async function emptyDocument(page: Page) {
  await page.getByRole('button', { name: de('Add'), exact: true }).click();
  await page.getByRole('button', { name: de('Document…') }).click();
  await page.getByRole('dialog').getByRole('textbox').fill('Release 0.6');
  await page.keyboard.press('Enter');
  await page
    .getByRole('textbox', { name: de('Text of {{title}}', { title: 'Release 0.6' }) })
    .click();
}

async function liveBlocks(page: Page) {
  await emptyDocument(page);
  const add = async (kind: string) => {
    await page.getByRole('button', { name: de('Insert live data') }).click();
    await page.getByRole('menuitem', { name: de(kind) }).click();
  };
  const show = async () => {
    const dialog = page.getByRole('dialog');
    await dialog.getByRole('button', { name: de('Show'), exact: true }).click();
    await dialog.waitFor({ state: 'hidden' });
  };
  await add('Record entries');
  await show();
  await add('Answers from messages');
  await page.getByRole('dialog').getByRole('textbox').first().fill('migration');
  await show();
}

async function newDocument(page: Page) {
  await emptyDocument(page);
  await page.keyboard.type('## Agenda\n- Review\nRelease\n\n> Before Friday\n\n');
  await page.getByRole('button', { name: de('Callout') }).click();
  await page.keyboard.type('Ask first\n\n');
  await page.getByRole('button', { name: de('Table') }).click();
  await page.getByRole('menuitem', { name: de('Insert a table') }).click();
  await page.keyboard.type('Step');
}

/** Every route, every tab and every dialog, in German. */

export const documentScreens: Screen[] = [
  { name: 'document', path: channel, ready, open: newDocument },
  { name: 'live-blocks', path: channel, ready, open: liveBlocks },
];

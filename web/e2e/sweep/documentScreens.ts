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

/** A document with the digest that #engineering's upkeep wrote. */
async function recentDigest(page: Page) {
  const channelId = new URL(page.url()).pathname.split('/')[2] ?? '';
  await page.evaluate(async (id) => {
    const { items } = (await (await fetch('/api/v1/agents')).json()) as {
      items: { id: string }[];
    };
    await fetch(`/api/v1/channels/${id}/upkeep`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ agentId: items[0]?.id }),
    });
    // The page's own mocks: no request writes what a run would.
    const mocks = '/src/features/workflows/mocks/upkeep.ts';
    const { mockDigest } = (await import(mocks)) as {
      mockDigest: (channelId: string, text: string) => void;
    };
    mockDigest(
      id,
      'Version 0.6 erscheint am **Freitag**.\n\n- Bob schreibt die Release Notes.\n- Offen: Wer testet die Migration?',
    );
  }, channelId);
  await emptyDocument(page);
  await page.getByRole('button', { name: de('Insert live data') }).click();
  await page.getByRole('menuitem', { name: de('Recent in this channel') }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: de('Show'), exact: true }).click();
  await dialog.waitFor({ state: 'hidden' });
  await expect(page.getByText('Freitag')).toBeVisible();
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
  { name: 'recent-block', path: channel, ready, open: recentDigest },
];

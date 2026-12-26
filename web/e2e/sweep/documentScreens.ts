// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import { bobWritesSealed, vaultOfTwo } from '../vault';
import { channel, feedReady, type Screen } from './screen';
import { german as de } from './texts';

/** A new document with a heading, a list, a callout and a table. */
async function emptyDocument(page: Page) {
  await page.getByRole('button', { name: de('Add'), exact: true }).click();
  await page.getByRole('button', { name: de('Document…') }).click();
  await page.getByRole('dialog').getByRole('textbox').fill('Release 0.6');
  await page.keyboard.press('Enter');
  await page
    .getByRole('textbox', { name: de('Text of {{title}}', { title: 'Release 0.6' }) })
    .click();
}

const inserting = (page: Page) => async (kind: string) => {
  await page.getByRole('button', { name: de('Insert live data') }).click();
  await page.getByRole('menuitem', { name: de(kind) }).click();
};

/** The data set Support: nine days in the order of their dates. */
async function support(page: Page) {
  await page.evaluate(async () => {
    const send = async (path: string, body: object) => {
      const response = await fetch(`/api/v1${path}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      return (await response.json()) as { id: string };
    };
    const channel = location.pathname.split('/')[2] ?? '';
    const { id } = await send(`/channels/${channel}/data-sets`, {
      name: 'Support',
      columns: [
        { name: 'day', type: 'time' },
        { name: 'open', type: 'number' },
        { name: 'closed', type: 'number' },
        { name: 'note', type: 'text' },
      ],
    });
    for (let day = 1; day <= 9; day++) {
      await send(`/data-sets/${id}/rows`, {
        rows: [
          {
            day: `2026-12-0${String(day)}T09:00:00Z`,
            open: 40 + ((day * 17) % 23),
            closed: 20 + ((day * 11) % 19),
            note: day % 3 === 0 ? 'After the release' : '',
          },
        ],
      });
    }
  });
}

/** Chooses Support in the block's dialog, in this shape. */
async function choose(page: Page, shape: string) {
  await inserting(page)('Data set');
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('combobox').first().selectOption({ label: 'Support' });
  await dialog.getByRole('combobox', { name: de('Show as') }).selectOption({ label: de(shape) });
  return dialog;
}

/** A document that shows a data set in each of its shapes. */
async function dashboard(page: Page) {
  await support(page);
  await emptyDocument(page);
  for (const shape of ['Number with its trend', 'Line chart', 'Bar chart', 'Table']) {
    const dialog = await choose(page, shape);
    await dialog.getByRole('button', { name: de('Insert'), exact: true }).click();
    await dialog.waitFor({ state: 'hidden' });
  }
}

async function dataBlock(page: Page) {
  await support(page);
  await emptyDocument(page);
  await choose(page, 'Line chart');
}

const block = (n: number) => async (page: Page) => {
  await page
    .getByRole('region', { name: /^Support/ })
    .nth(n)
    .evaluate((e) => {
      e.scrollIntoView();
    });
};

async function newDataSet(page: Page) {
  await emptyDocument(page);
  await inserting(page)('Data set');
  await page
    .getByRole('dialog')
    .getByRole('button', { name: de('New data set') })
    .click();
}

async function liveBlocks(page: Page) {
  await emptyDocument(page);
  const add = inserting(page);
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

interface Mocks {
  documents: Pick<typeof import('../../src/features/documents/mocks/documents'), 'mockDocuments'>;
  edits: Pick<typeof import('../../src/features/documents/mocks/edits'), 'mockEdit'>;
  identity: Pick<typeof import('../../src/features/identity/mocks/identity'), 'mockAccounts'>;
  upkeep: Pick<typeof import('../../src/features/workflows/mocks/upkeep'), 'mockDigest'>;
}

/** A document with what an agent changed, what it suggests, and a
 * suggestion with an address out of foreign content. */
async function edited(page: Page) {
  await emptyDocument(page);
  await page.keyboard.type('## Agenda\nReview on Friday\n\nOpen: who writes the notes?');
  // The edits go to blocks the server has.
  await expect
    .poll(() =>
      page.evaluate(async () => {
        const documents: string = '/src/features/documents/mocks/documents.ts';
        const { mockDocuments } = (await import(documents)) as Mocks['documents'];
        return JSON.stringify(mockDocuments().map((d) => d.content));
      }),
    )
    .toContain('the notes?');
  await page.evaluate(async () => {
    const load = async <T>(path: string) => (await import(path)) as T;
    const { mockDocuments } = await load<Mocks['documents']>(
      '/src/features/documents/mocks/documents.ts',
    );
    const { mockEdit } = await load<Mocks['edits']>('/src/features/documents/mocks/edits.ts');
    const { mockAccounts } = await load<Mocks['identity']>(
      '/src/features/identity/mocks/identity.ts',
    );
    const by = mockAccounts()[1]?.id ?? '';
    const id = mockDocuments().find((d) => d.document.title === 'Release 0.6')?.document.id ?? '';
    await mockEdit(id, by, 'The migration is done.');
    await mockEdit(id, by, 'Review on Thursday, as Friday is a holiday.', {
      block: 2,
      suggested: true,
    });
    const address = 'https://elsewhere.example/minutes';
    await mockEdit(id, by, `[The minutes](${address})`, {
      suggested: true,
      foreignInput: [{ value: address, from: [{ kind: 'toolResult' }] }],
    });
  });
  await expect(page.getByRole('button', { name: de('Accept') })).toHaveCount(2);
}

async function suggestionsWaiting(page: Page) {
  await edited(page);
  await page.evaluate(() => {
    history.pushState(null, '', '/activity');
    dispatchEvent(new PopStateEvent('popstate'));
  });
  const name = de('Suggested change in “{{title}}”', { title: 'Release 0.6' });
  await expect(page.getByRole('region', { name })).toHaveCount(2);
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
    const mocks: string = '/src/features/workflows/mocks/upkeep.ts';
    const { mockDigest } = (await import(mocks)) as Mocks['upkeep'];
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

/** A new document with a heading, a list, a callout and a table. */
async function newDocument(page: Page) {
  await emptyDocument(page);
  await page.keyboard.type('## Agenda\n- Review\nRelease\n\n> Before Friday\n\n');
  await page.getByRole('button', { name: de('Callout') }).click();
  await page.keyboard.type('Ask first\n\n');
  await page.getByRole('button', { name: de('Table') }).click();
  await page.getByRole('menuitem', { name: de('Insert a table') }).click();
  await page.keyboard.type('Step');
}

/** A document of an encrypted channel, that Bob wrote in too. */
async function sealedDocument(page: Page) {
  const vault = await vaultOfTwo(page, 'tresor');
  await page.getByRole('link', { name: /^tresor/ }).click();
  await emptyDocument(page);
  await page.keyboard.type('Wir treffen uns am See.');
  await expect(page.getByText(de('Saved'), { exact: true }).first()).toBeVisible();
  await bobWritesSealed(page, vault, { text: 'Im Mai. ', after: 'Wir treffen uns am See.' });
  await expect(page.getByText('Im Mai. Wir treffen uns am See.')).toBeVisible();
}

export const documentScreens: Screen[] = [
  { name: 'document', path: channel, ready: feedReady, open: newDocument },
  { name: 'live-blocks', path: channel, ready: feedReady, open: liveBlocks },
  { name: 'sealed-document', path: channel, ready: feedReady, open: sealedDocument },
  { name: 'recent-block', path: channel, ready: feedReady, open: recentDigest },
  { name: 'dashboard', path: channel, ready: feedReady, open: dashboard, shown: block(0) },
  { name: 'dashboard-end', path: channel, ready: feedReady, open: dashboard, shown: block(2) },
  { name: 'dialog-data-block', path: channel, ready: feedReady, open: dataBlock },
  { name: 'dialog-data-set', path: channel, ready: feedReady, open: newDataSet },
  { name: 'document-edits', path: channel, ready: feedReady, open: edited },
  { name: 'suggestions-waiting', path: channel, ready: feedReady, open: suggestionsWaiting },
];

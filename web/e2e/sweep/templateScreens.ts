// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Screen } from './screen';
import { german as de } from './texts';

// The templates' screens: the standup opened with its form beside the
// preview of what it creates, and the standup once applied. The shipped
// templates' mock is in src/features/templates/mocks/templates.ts, with
// the template's own German texts.

const path = () => '/settings/ai/templates';

/** Opens the standup and chooses #general, so the preview shows every
 * part. */
async function openStandup(page: Page) {
  await page.getByRole('button', { name: 'Tägliches Standup' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('combobox', { name: /Kanal des Standups/ }).fill('#general');
  await page.getByRole('option', { name: '#general' }).click();
  await expect(
    dialog.getByText(de('Applying creates the parts below, with your rights.')),
  ).toBeVisible();
}

/** Applies the standup in #general and opens it under Applied templates. */
async function openApplied(page: Page) {
  await openStandup(page);
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: de('Apply'), exact: true }).click();
  // "Done" is another word in German where a thing is done, not closed.
  await dialog.getByRole('button', { name: 'Fertig', exact: true }).click();
  await page
    .getByRole('region', { name: de('Applied templates') })
    .getByRole('button', { name: 'Tägliches Standup' })
    .click();
  await expect(page.getByRole('dialog', { name: 'Tägliches Standup' })).toBeVisible();
}

/** Opens the template with a new channel and names a guest. */
async function openProject(page: Page) {
  await page.getByRole('button', { name: 'Projektkanal' }).click();
  const dialog = page.getByRole('dialog');
  const guests = dialog.getByRole('textbox', { name: /Gäste/ });
  await guests.fill('eva@kunde.example');
  await guests.press('Enter');
  await expect(
    dialog.getByText(
      de('Applying invites these guests to this channel alone, once everything else is created.'),
    ),
  ).toBeVisible();
}

/** Opens the template with a data set and a document in #general. */
async function openDashboard(page: Page) {
  await page.getByRole('button', { name: 'Dashboard' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('combobox', { name: /Kanal des Dashboards/ }).fill('#general');
  await page.getByRole('option', { name: '#general' }).click();
  await expect(
    dialog.getByText(de('Stays turned off until you have checked it and turn it on')),
  ).toBeVisible();
}

/** Opens the template with a workflow for each of two channels. */
async function openDigest(page: Page) {
  await page.getByRole('button', { name: 'Wochenübersicht' }).click();
  const dialog = page.getByRole('dialog');
  const channels = dialog.getByRole('combobox', { name: /Kanäle, die gelesen werden/ });
  for (const name of ['general', 'engineering']) {
    await channels.fill(name);
    await page.getByRole('option', { name: `#${name}` }).click();
  }
  await expect(dialog.getByRole('heading', { name: /Weekly digest: / })).toHaveCount(2);
}

/** Opens the template whose workflow repeats steps, in #general. */
async function openIncident(page: Page) {
  await page.getByRole('button', { name: 'Vorfallbegleitung' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('combobox', { name: /Kanal für Vorfälle/ }).fill('#general');
  await page.getByRole('option', { name: '#general' }).click();
  await dialog.getByRole('textbox', { name: /Schaltfläche/ }).fill('Behoben');
  await expect(dialog.getByText('Behoben', { exact: true })).toBeVisible();
  // The steps that repeat, and what comes after them.
  await dialog.getByRole('heading', { name: /^Schritt 2: / }).scrollIntoViewIfNeeded();
}

/** The texts of a template drafted from an agent, to read before it is
 * stored. */
async function openDraft(page: Page) {
  await page.getByRole('button', { name: de('Continue'), exact: true }).click();
  await expect(page.getByRole('dialog', { name: de('Check the texts') })).toBeVisible();
}

/** Stores that draft and opens it to change it. */
async function openWritten(page: Page) {
  await openDraft(page);
  await page.getByRole('button', { name: de('Save template'), exact: true }).click();
  await page.getByRole('button', { name: 'Agent', exact: true }).click();
  await page.getByRole('button', { name: de('Change or delete'), exact: true }).click();
  await expect(page.getByText(de('How it shows in the gallery'))).toBeHidden();
  await expect(page.getByRole('button', { name: de('Delete template') })).toBeVisible();
}

/** Applies a written template, changes it as its author does, and opens
 * its update. */
async function openUpdate(page: Page) {
  await page.evaluate(async () => {
    const send = async (method: string, path: string, body: object) => {
      const answer = await fetch(`/api/v1/${path}`, {
        method,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      });
      return (await answer.json()) as { id: string };
    };
    const definition = (instructions: string) => ({
      id: 'faq',
      version: 1,
      texts: { de: { title: 'Fragen im Team', summary: 'Beantwortet Fragen.' } },
      parts: [{ kind: 'agent', displayName: 'Auskunft', instructions }],
    });
    const { id } = await send('POST', 'agent-templates', {
      scope: 'workspace',
      definition: definition('Beantworte Fragen aus dem Kanal.'),
    });
    await send('POST', 'applied-agent-templates', {
      templateId: id,
      templateVersion: 1,
      values: {},
      agent: { owner: 'me', provider: 'anthropic', model: 'claude-sonnet-5-5' },
    });
    await send('PUT', `agent-templates/${id}`, {
      version: 1,
      definition: definition('Beantworte Fragen aus dem Kanal kurz und nenne die Quelle.'),
    });
  });
  await page
    .getByRole('region', { name: de('Applied templates') })
    .getByRole('button', { name: 'Fragen im Team' })
    .click();
  await page.getByRole('button', { name: de('Update'), exact: true }).click();
  await page.getByRole('button', { name: de('What it says now') }).click();
}

// The mock drafts the same from every agent.
const fromAgent = () => `${path()}?from=0193a5d0-0000-7000-9000-000000000001`;

export const templateScreens: Screen[] = [
  {
    name: 'dialog-template-import',
    path,
    open: async (page) => {
      await page.getByRole('button', { name: de('Import template') }).click();
      await expect(page.getByRole('dialog', { name: de('Import template') })).toBeVisible();
    },
  },
  { name: 'dialog-template-save', path: fromAgent },
  { name: 'dialog-template-draft', path: fromAgent, open: openDraft },
  { name: 'dialog-template-written', path: fromAgent, open: openWritten },
  { name: 'dialog-template-incident', path, open: openIncident },
  { name: 'dialog-template-digest', path, open: openDigest },
  { name: 'dialog-template-dashboard', path, open: openDashboard },
  { name: 'dialog-template', path, open: openStandup },
  { name: 'dialog-template-applied', path, open: openApplied },
  { name: 'dialog-template-update', path, open: openUpdate },
  { name: 'dialog-template-channel', path, open: openProject },
  {
    // Applied: the guests' links, shown this once.
    name: 'dialog-template-invited',
    path,
    open: async (page) => {
      await openProject(page);
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('button', { name: de('Apply'), exact: true }).click();
      await expect(
        dialog.getByText(de('Hand each guest their link: it is shown only now.')),
      ).toBeVisible();
    },
  },
  {
    // Removed: what became of each part, in the record that stays open.
    name: 'dialog-template-removed',
    path,
    open: async (page) => {
      await openApplied(page);
      const record = page.getByRole('dialog', { name: 'Tägliches Standup' });
      await record.getByRole('button', { name: de('Remove'), exact: true }).click();
      await page
        .getByRole('dialog', { name: de('Remove the applied template') })
        .getByRole('button', { name: de('Remove'), exact: true })
        .click();
      await expect(
        record.getByText(de('The template is removed. Here is what became of each part.')),
      ).toBeVisible();
    },
  },
];

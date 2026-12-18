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

export const templateScreens: Screen[] = [
  { name: 'dialog-template', path, open: openStandup },
  {
    name: 'dialog-template-applied',
    path,
    open: async (page) => {
      await openStandup(page);
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('button', { name: de('Apply'), exact: true }).click();
      await dialog.getByRole('button', { name: de('Done'), exact: true }).click();
      await page
        .getByRole('region', { name: de('Applied templates') })
        .getByRole('button', { name: 'Tägliches Standup' })
        .click();
      await expect(page.getByRole('dialog', { name: 'Tägliches Standup' })).toBeVisible();
    },
  },
];

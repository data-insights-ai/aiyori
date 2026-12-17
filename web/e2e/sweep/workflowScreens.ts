// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Ids, Screen } from './screen';
import { german as de } from './texts';

// The workflows' screens: #general's Workflows tab, a workflow's record,
// a run, and the list editor. The workflows' seed is in #general
// (src/features/workflows/mocks/seed.ts).

const generalWorkflows = (ids: Ids) => `/channels/${ids.general}/details/workflows`;

/** Opens the standup's record, then its editor. */
async function editStandup(page: Page) {
  await page.getByRole('button', { name: 'Daily standup' }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: de('Edit'), exact: true })
    .click();
}

export const workflowScreens: Screen[] = [
  { name: 'details-workflows', path: generalWorkflows },
  {
    // A workflow with its runs, then a run with its steps.
    name: 'dialog-workflow',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  {
    name: 'dialog-workflow-run',
    path: generalWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Daily standup' }).click();
      const runs = page.getByRole('region', { name: de('Latest runs') });
      await runs.getByRole('button').first().click();
      await expect(page.getByRole('list', { name: de('Steps') })).toBeVisible();
    },
  },
  {
    // The list editor on the standup: its trigger and steps as cards.
    name: 'dialog-workflow-editor',
    path: generalWorkflows,
    open: async (page) => {
      await editStandup(page);
      await expect(page.getByRole('button', { name: de('Add step') }).first()).toBeVisible();
    },
  },
  {
    // A condition's branch with a step in it: the indented cards, their
    // headings and Move buttons at the narrowest widths.
    name: 'dialog-workflow-editor-nested',
    path: generalWorkflows,
    open: async (page) => {
      await editStandup(page);
      const dialog = page.getByRole('dialog');
      await dialog
        .getByRole('combobox', { name: de('Kind of the next step') })
        .last()
        .selectOption({ label: de('Condition') });
      await dialog
        .getByRole('button', { name: de('Add step') })
        .last()
        .click();
      const branch = dialog.locator('.workflow-editor-branch').first();
      await branch.getByRole('button', { name: de('Add step') }).click();
      await branch.getByRole('button', { name: de('Move up') }).scrollIntoViewIfNeeded();
    },
  },
  {
    name: 'dialog-workflow-new',
    path: generalWorkflows,
    open: async (page) => {
      await page
        .getByRole('button', { name: de('New workflow') })
        .first()
        .click();
      await expect(page.getByRole('button', { name: de('Add step') }).first()).toBeVisible();
    },
  },
];

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Ids, Screen } from './screen';
import { german as de } from './texts';

// The workflows' screens: #general's Workflows tab, a workflow's record,
// a run, the list editor, and a new workspace workflow's from the admins'
// overview. The workflows' seed is in #general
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

/** Opens the standup's editor and adds a step of the kind with the
 * English label at its end. */
async function addLastStep(page: Page, kind: string) {
  await editStandup(page);
  const dialog = page.getByRole('dialog');
  await dialog
    .getByRole('combobox', { name: de('Kind of the next step') })
    .last()
    .selectOption({ label: de(kind) });
  await dialog
    .getByRole('button', { name: de('Add step') })
    .last()
    .click();
}

/** The first branch of the condition the nested screen adds. */
const branch = (page: Page) => page.getByRole('dialog').locator('.workflow-editor-branch').first();

/** Puts the label customer on #general, which brings the seeded
 * workspace workflow there; the open tab refetches on the label's event. */
async function labelGeneral(page: Page, general: string) {
  await page.evaluate(async (channelId) => {
    const labels = (await (await fetch('/api/v1/labels')).json()) as {
      items: { id: string; name: string }[];
    };
    const customer = labels.items.find((l) => l.name === 'customer')?.id ?? '';
    await fetch(`/api/v1/channels/${channelId}/labels/${customer}`, { method: 'PUT' });
  }, general);
}

export const workflowScreens: Screen[] = [
  { name: 'details-workflows', path: generalWorkflows },
  {
    // A workspace workflow the label customer brings, beside the
    // channel's own.
    name: 'details-workflows-labeled',
    path: generalWorkflows,
    open: async (page) => {
      const general = new URL(page.url()).pathname.split('/')[2] ?? '';
      await labelGeneral(page, general);
      await expect(
        page.getByText(de('via label {{label}}', { label: 'customer' })).first(),
      ).toBeVisible();
    },
  },
  {
    // The seeded workspace workflow paused in #general alone, opened
    // there: an admin resumes it in this channel.
    name: 'dialog-workflow-paused-here',
    path: generalWorkflows,
    open: async (page) => {
      const general = new URL(page.url()).pathname.split('/')[2] ?? '';
      await labelGeneral(page, general);
      await page.getByRole('button', { name: 'Customer check-in' }).click();
      await expect(page.getByRole('button', { name: de('Resume in this channel') })).toBeVisible();
    },
  },
  {
    // The admins' overview of that workflow: the channels it paused in,
    // each with Resume.
    name: 'dialog-workflow-paused-channels',
    path: () => '/admin/workflows',
    open: async (page) => {
      await page
        .getByRole('region', { name: de('Workspace workflows') })
        .getByRole('button', { name: 'Customer check-in' })
        .click();
      await expect(
        page.getByRole('region', { name: de('Paused in these channels') }),
      ).toBeVisible();
    },
  },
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
      await addLastStep(page, 'If … otherwise');
      await branch(page)
        .getByRole('button', { name: de('Add step') })
        .click();
    },
    // The dialog's body scrolled to the branch, its heading at the top,
    // until it stays there: the phone layout mounts the dialog anew.
    shown: async (page) => {
      await expect(async () => {
        const offset = await branch(page).evaluate(async (e) => {
          const body = e.closest('.di-dialog-body');
          if (!body) return Infinity;
          body.scrollTop += e.getBoundingClientRect().top - body.getBoundingClientRect().top;
          await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
          return e.getBoundingClientRect().top - body.getBoundingClientRect().top;
        });
        expect(Math.abs(offset)).toBeLessThan(2);
      }).toPass();
    },
  },
  {
    // The admins' editor of a new workspace workflow: its label field.
    name: 'dialog-workflow-new-workspace',
    path: () => '/admin/workflows',
    open: async (page) => {
      await page
        .getByRole('region', { name: de('Workspace workflows') })
        .getByRole('button', { name: de('New workflow') })
        .click();
      await expect(page.getByRole('button', { name: de('Add step') }).first()).toBeVisible();
    },
  },
  {
    // A poll step added last: its question, its options as a list, its
    // votes as a choice, and its results offered to later steps.
    name: 'dialog-workflow-editor-poll',
    path: generalWorkflows,
    open: async (page) => {
      await addLastStep(page, 'Start a poll');
      await expect(
        page.getByRole('dialog').getByRole('combobox', { name: de('Votes') }),
      ).toBeVisible();
    },
    shown: async (page) => {
      await page
        .getByRole('dialog')
        .getByRole('combobox', { name: de('Votes') })
        .scrollIntoViewIfNeeded();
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

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Page } from '@playwright/test';

import type { Ids, Screen } from './screen';
import { german as de } from './texts';

// The workflows' screens: #general's Workflows tab, a workflow's record,
// a run, the builder, and a new workspace workflow's from the admins'
// overview. The workflows' seed is in #general
// (src/features/workflows/mocks/seed.ts).

const generalWorkflows = (ids: Ids) => `/channels/${ids.general}/details/workflows`;
const engineeringWorkflows = (ids: Ids) => `/channels/${ids.engineering}/details/workflows`;

/** Opens the standup's record, then its builder. */
async function editStandup(page: Page) {
  await page.getByRole('button', { name: 'Daily standup' }).click();
  await page
    .getByRole('dialog')
    .getByRole('button', { name: de('Edit'), exact: true })
    .click();
  await expect(page.getByRole('heading', { name: 'Daily standup', level: 1 })).toBeVisible();
}

/** Opens the standup's builder and adds a step of the kind with the
 * English label at its end, whose form then opens. */
async function addLastStep(page: Page, kind: string) {
  await editStandup(page);
  await page
    .getByRole('button', { name: de('Add step at the end') })
    .last()
    .click();
  const dialog = page.getByRole('dialog', { name: de('Add step') });
  await dialog
    .getByRole('combobox', { name: de('Kind of the next step') })
    .selectOption({ label: de(kind) });
  await dialog.getByRole('button', { name: de('Add step') }).click();
  await expect(dialog).toBeHidden();
}

/** The first branch of the condition the nested screen adds. */
const branch = (page: Page) =>
  page.getByRole('region', {
    name: de('Branch {{n}} of {{count}}: {{name}}', { n: 1, count: 2, name: de('If it holds') }),
  });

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

/** A workflow's latest run with its steps. */
async function openLatestRun(page: Page, workflow: string) {
  await page.getByRole('button', { name: workflow }).click();
  const runs = page.getByRole('region', { name: de('Latest runs') });
  await runs.getByRole('button').first().click();
  await expect(page.getByRole('list', { name: de('Steps') })).toBeVisible();
}

/** Opens the settings of the channel's upkeep and chooses its agent. */
async function upkeepSettings(page: Page) {
  await page
    .getByRole('region', { name: de('Channel upkeep') })
    .getByRole('button', { name: de('Turn on') })
    .click();
  const agents = page.getByRole('dialog').getByRole('combobox');
  await expect(agents.getByRole('option').nth(1)).toBeAttached();
  await agents.selectOption({ index: 1 });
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
    // What a channel's upkeep does, its agent and when it runs.
    name: 'dialog-upkeep',
    path: generalWorkflows,
    open: upkeepSettings,
  },
  {
    // The upkeep turned on: a workflow of the list, with its settings below.
    name: 'details-workflows-upkeep',
    path: generalWorkflows,
    open: async (page) => {
      await upkeepSettings(page);
      await page
        .getByRole('dialog')
        .getByRole('button', { name: de('Turn on') })
        .click();
      await expect(page.getByRole('button', { name: de('Change upkeep') })).toBeVisible();
    },
    shown: async (page) => {
      await page.getByRole('button', { name: de('Change upkeep') }).scrollIntoViewIfNeeded();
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
    open: (page) => openLatestRun(page, 'Daily standup'),
  },
  {
    // A run through a condition: the branch taken, and what did not run.
    name: 'dialog-workflow-run-branches',
    path: generalWorkflows,
    open: (page) => openLatestRun(page, 'Welcome new members'),
  },
  {
    // A run whose call waits for a yes: what it sends, and the question.
    name: 'dialog-workflow-run-call',
    path: engineeringWorkflows,
    open: async (page) => {
      await openLatestRun(page, 'Order hardware');
      await expect(page.getByText(/48000 EUR/)).toBeVisible();
    },
  },
  {
    // The standup's builder: its list, the trigger's form beside it.
    name: 'workflow-builder',
    path: generalWorkflows,
    open: async (page) => {
      await editStandup(page);
      await expect(page.getByRole('button', { name: de('Save version') })).toBeVisible();
    },
  },
  {
    // A condition's branch with a step in it: the indented rows, their
    // headings and Move buttons at the narrowest widths.
    name: 'workflow-builder-nested',
    path: generalWorkflows,
    open: async (page) => {
      await addLastStep(page, 'If … otherwise');
      if (await page.getByRole('dialog').isVisible()) await page.keyboard.press('Escape');
      await branch(page)
        .getByRole('button', { name: de('Add step at the end') })
        .click();
      await page
        .getByRole('dialog', { name: de('Add step') })
        .getByRole('button', { name: de('Add step') })
        .click();
    },
    shown: async (page) => {
      if (await page.getByRole('dialog').isVisible()) await page.keyboard.press('Escape');
      await branch(page).scrollIntoViewIfNeeded();
    },
  },
  {
    // A parallel step added last: its two branches, each with its drop point.
    name: 'workflow-builder-parallel',
    path: generalWorkflows,
    open: async (page) => {
      await addLastStep(page, 'Run branches side by side');
      await expect(page.getByRole('button', { name: de('Add branch') })).toBeAttached();
    },
  },
  {
    // The admins' builder of a new workspace workflow: its label field.
    name: 'workflow-builder-new-workspace',
    path: () => '/admin/workflows',
    open: async (page) => {
      await page
        .getByRole('region', { name: de('Workspace workflows') })
        .getByRole('button', { name: de('New workflow') })
        .click();
      await expect(page.getByRole('button', { name: de('Add step at the end') })).toBeVisible();
    },
  },
  {
    // A poll step added last: its form, with its question, its options as
    // a list, its votes as a choice.
    name: 'workflow-builder-poll',
    path: generalWorkflows,
    open: async (page) => {
      await addLastStep(page, 'Start a poll');
      await expect(page.getByRole('combobox', { name: de('Votes') })).toBeVisible();
    },
    shown: async (page) => {
      await page.getByRole('combobox', { name: de('Votes') }).scrollIntoViewIfNeeded();
    },
  },
  {
    // #engineering's copied webhooks in its list, and the incoming one's
    // trigger with its name of its own allowed.
    name: 'workflow-builder-webhook',
    path: engineeringWorkflows,
    open: async (page) => {
      await page.getByRole('button', { name: 'Deploy bot' }).click();
      await page
        .getByRole('dialog')
        .getByRole('button', { name: de('Edit'), exact: true })
        .click();
      await expect(
        page.getByRole('checkbox', { name: de('Allow a name and icon of its own') }),
      ).toBeChecked();
    },
  },
  {
    name: 'workflow-builder-new',
    path: generalWorkflows,
    open: async (page) => {
      await page
        .getByRole('button', { name: de('New workflow') })
        .first()
        .click();
      await expect(page.getByRole('button', { name: de('Add step at the end') })).toBeVisible();
    },
  },
];

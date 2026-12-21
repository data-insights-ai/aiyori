// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect } from '@playwright/test';

import type { Screen } from './screen';
import { german as de } from './texts';

// The agents' screens on Settings → Agents: a hosted agent's record,
// "New agent" with its choice of where an agent runs, and an agent's own
// rules for agents. The agents' mock is in src/features/invocations/mocks.

export const agentScreens: Screen[] = [
  {
    // A hosted agent's record, with what only hosted agents have.
    name: 'dialog-agent',
    path: () => '/settings/agents',
    open: async (page) => {
      await page.getByRole('button', { name: 'Research Aid' }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  {
    name: 'dialog-new-agent',
    path: () => '/settings/agents',
    open: async (page) => {
      await page.getByRole('button', { name: de('New agent') }).click();
      await expect(page.getByRole('dialog')).toBeVisible();
    },
  },
  {
    // An agent's rules for agents, opened in its record.
    name: 'dialog-agent-rules',
    path: () => '/settings/agents',
    open: async (page) => {
      await page.getByRole('button', { name: 'Research Aid' }).click();
      const dialog = page.getByRole('dialog');
      await dialog.getByRole('button', { name: 'Regeln für Research Aid' }).click();
      await expect(dialog.getByRole('note').first()).toBeVisible();
    },
    // A phone's layout mounts the page again, which closes the record.
    shown: async (page) => {
      if (await page.getByRole('dialog').isVisible()) return;
      await page.getByRole('button', { name: 'Research Aid' }).click();
      await page
        .getByRole('dialog')
        .getByRole('button', { name: 'Regeln für Research Aid' })
        .click();
    },
  },
];

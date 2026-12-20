// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Locator, type Page } from '@playwright/test';

import { onPhone } from './navigation';

// The workflow builder's actions (src/features/workflows/builder): a
// step's form opens beside the list at a desk and over it on a phone.

/** The open form titled `title` ("What starts it", "Step 2: Post a message"), once shown. */
async function formOf(page: Page, title: string): Promise<Locator> {
  const form = onPhone(page)
    ? page.getByRole('dialog', { name: title })
    : page.getByRole('region', { name: title, exact: true });
  await expect(form).toBeVisible();
  return form;
}

/** Opens the form of the trigger or step whose row's button is `row`
 * ("On a schedule", "Step 2: Post a message") and returns it, titled `title`. */
export async function openStepForm(page: Page, row: string, title = row): Promise<Locator> {
  await page.getByRole('button', { name: row, exact: true }).first().click();
  return formOf(page, title);
}

/** Closes the step's form where it covers the list: on a phone. */
export async function closeStepForm(page: Page) {
  if (!onPhone(page)) return;
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).first().click();
  await expect(page.getByRole('dialog')).toBeHidden();
}

/** Adds a step of `kind` at the drop point `at` ("Add step at the end"),
 * whose form, titled `title`, then opens; returns that form. */
export async function addWorkflowStep(page: Page, at: string, kind: string, title: string) {
  await page.getByRole('button', { name: at }).last().click();
  const dialog = page.getByRole('dialog', { name: 'Add step' });
  await dialog
    .getByRole('combobox', { name: 'Kind of the next step' })
    .selectOption({ label: kind });
  await dialog.getByRole('button', { name: 'Add step' }).click();
  return formOf(page, title);
}

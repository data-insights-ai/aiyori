// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// End-to-end encryption on the mock server, for the specs that need an
// encrypted channel: an admin allows them, the person sets up this
// device's keys with a passkey (Chromium's virtual authenticator and its
// PRF), and creates one.
import type { Page } from '@playwright/test';

import { expect } from './test';
import { conversations, openTab } from './navigation';

// A one-page PDF without a cross-reference table, which pdf.js rebuilds.
export const tinyPdf = Buffer.from(
  '%PDF-1.4\n1 0 obj <</Type/Catalog/Pages 2 0 R>> endobj\n' +
    '2 0 obj <</Type/Pages/Kids[3 0 R]/Count 1>> endobj\n' +
    '3 0 obj <</Type/Page/Parent 2 0 R/MediaBox[0 0 200 100]>> endobj\n' +
    'trailer <</Root 1 0 R>>\n%%EOF\n',
);

/** Turns encrypted channels on in the workspace's rules (an admin). */
export async function allowEncryptedChannels(page: Page) {
  await openTab(page, 'Administration', 'Workspace');
  const rules = page.getByRole('region', { name: 'Rules', exact: true });
  await rules.getByRole('button', { name: 'Edit' }).click();
  await rules.getByRole('checkbox', { name: /End-to-end encrypted channels/ }).check();
  await rules.getByRole('button', { name: 'Save' }).click();
  await expect(rules.getByRole('button', { name: 'Edit' })).toBeVisible();
}

/** Sets up this device's keys with a passkey and answers the recovery
 * code it shows; `check` runs while the code shows. */
export async function setUpKeys(page: Page, check: () => Promise<void> = async () => {}) {
  await openTab(page, 'Settings', 'Encryption');
  await page.getByRole('button', { name: 'Set up with a passkey' }).click();
  const shown = page.locator('code[aria-label="Recovery code"]');
  await expect(shown).toHaveText(/^\w{4}(-\w{4})+$/);
  const code = (await shown.textContent()) ?? '';
  await check();
  await page.getByLabel('Type the last group of the code').fill(code.split('-').at(-1) ?? '');
  await page.getByRole('button', { name: 'I saved the code' }).click();
  await expect(page.getByRole('button', { name: 'Renew the recovery code' })).toBeVisible();
}

/** Creates the private encrypted channel name and returns its composer. */
export async function createEncryptedChannel(page: Page, name: string) {
  const sidebar = await conversations(page);
  await sidebar.getByRole('link', { name: 'Browse channels' }).click();
  await page.getByRole('button', { name: 'Create a channel' }).click();
  await page.getByLabel('Name').fill(name);
  await page.getByRole('radio', { name: /Private/ }).check();
  await page.getByRole('checkbox', { name: /End-to-end encrypted/ }).check();
  await page.getByRole('button', { name: 'Create channel' }).click();
  return page.getByRole('textbox', { name: `Message #${name}` });
}

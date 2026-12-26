// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A document of an encrypted channel in a real browser: each device's
// crypto worker seals what its person writes and opens the other's. What a
// device refuses and how members choose between texts is in
// src/features/documents/page/encryptedDocument.test.tsx.
import { expect, test } from './test';
import { expectAccessible } from './accessibility';
import { conversations, openConversation } from './navigation';
import { join } from './passkeys';
import { bobWritesSealed, vaultOfTwo } from './vault';

test('two people write a document in an encrypted channel, and one comes back to it', async ({
  page,
}) => {
  await join(page, 'Ada');
  await conversations(page);
  const vault = await vaultOfTwo(page, 'vault');
  await openConversation(page, /^vault/);
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.getByRole('button', { name: 'Document…' }).click();
  const dialog = page.getByRole('dialog', { name: 'New document' });
  await dialog.getByRole('textbox', { name: 'Title' }).fill('Offsite');
  await page.keyboard.press('Enter');
  const text = page.getByRole('textbox', { name: 'Text of Offsite' });
  await text.click();
  await page.keyboard.type('Ada writes a whole sentence.');
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await bobWritesSealed(page, vault, {
    text: 'Bob: hello! ',
    after: 'Ada writes a whole sentence.',
  });
  await expect(text).toHaveText('Bob: hello! Ada writes a whole sentence.');
  await page.keyboard.type(' More.');
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await expectAccessible(page);

  // She leaves, he goes on, and she comes back to what both wrote.
  await page.getByRole('link', { name: 'Back to #vault' }).click();
  await bobWritesSealed(page, vault, {
    text: 'Good news. ',
    after: 'Bob: hello! Ada writes a whole sentence. More.',
  });
  await page.getByRole('link', { name: 'Open Offsite' }).click();
  await expect(text).toHaveText('Good news. Bob: hello! Ada writes a whole sentence. More.');
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await expectAccessible(page);
});

// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// End-to-end encryption in the browser on the mock server, with
// Chromium's virtual authenticator and its PRF: setting up keys shows the
// recovery code until its last group is typed back, an admin turns
// encrypted channels on, and the first message of a new encrypted channel
// is written, encrypted and read back, with a PDF the viewer opens from
// the bytes this device decrypts.
import { expect, test } from './test';
import { send, sendFile } from './chat';
import { allowEncryptedChannels, createEncryptedChannel, setUpKeys, tinyPdf } from './encrypted';
import { conversations } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a person sets up keys, then writes the first message of an encrypted channel', async ({
  page,
}) => {
  await join(page, 'Ada');
  await conversations(page);
  await allowEncryptedChannels(page);
  await setUpKeys(page, () => expectAccessible(page));

  const composer = await createEncryptedChannel(page, 'vault');
  // The header marks it, on a phone by its lock alone.
  await expect(
    page.getByRole('heading', { level: 1 }).getByRole('img', { name: 'End-to-end encrypted' }),
  ).toBeVisible();
  await composer.fill('the first secret');
  await send(page, composer);
  // Sent: in the list of messages, opened on this device, the composer
  // empty and no error.
  const list = page.getByRole('feed', { name: 'Messages' });
  await expect(list.getByText('the first secret', { exact: true })).toBeVisible();
  await expect(composer).toHaveText('');
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(list.getByText('Unverified sender')).toHaveCount(0);

  await sendFile(
    page,
    composer,
    { name: 'plan.pdf', mimeType: 'application/pdf', buffer: tinyPdf },
    'the plan',
  );
  // Saved, the file is the plaintext this device decrypted.
  const saving = page.waitForEvent('download');
  await list.getByRole('button', { name: /^Download plan\.pdf/ }).click();
  const saved = await saving;
  expect(saved.suggestedFilename()).toBe('plan.pdf');
  expect(await saved.failure()).toBeNull();
  await list.getByRole('button', { name: 'View plan.pdf' }).click();
  const viewer = page.getByRole('dialog', { name: 'plan.pdf' });
  await expect(viewer.getByRole('img', { name: 'plan.pdf, page 1' })).toBeVisible();
  await expect(viewer.getByRole('button', { name: 'Download' })).toBeVisible();
});

test('a device whose store vanished while open offers to restore it from the backup', async ({
  page,
}) => {
  await join(page, 'Ada');
  await conversations(page);
  await setUpKeys(page);

  // The site's data cleared while the page is open: the store is deleted
  // under the crypto worker, which lets it go.
  await page.evaluate(async () => {
    const stores = await indexedDB.databases();
    const name = stores.map((s) => s.name).find((n) => n?.startsWith('aiyori-e2ee-'));
    if (!name) throw new Error('no store');
    await new Promise((resolve, reject) => {
      const r = indexedDB.deleteDatabase(name);
      r.onsuccess = resolve;
      r.onerror = reject;
    });
  });
  await expect(page.getByRole('button', { name: 'Open with a passkey' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Renew the recovery code' })).toHaveCount(0);
  await expectAccessible(page);
});

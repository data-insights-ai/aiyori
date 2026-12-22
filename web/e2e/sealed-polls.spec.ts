// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll in an encrypted channel in a real browser: the crypto
// worker seals the question, the options and the vote, and opens and
// tallies the ballot back on this device. Two devices tallying alike run
// in src/features/encryption/polls/sealedPoll.test.tsx: the mock server
// lives in one page.
import { expect, test } from './test';
import { startPoll } from './chat';
import { allowEncryptedChannels, createEncryptedChannel, setUpKeys } from './encrypted';
import { conversations } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a poll in an encrypted channel is sealed, voted on and tallied on the device', async ({
  page,
}) => {
  await join(page, 'Ada');
  await conversations(page);
  await allowEncryptedChannels(page);
  await setUpKeys(page);
  await createEncryptedChannel(page, 'vault');

  const poll = await startPoll(page, 'Where do we meet?', ['Vienna', 'Graz']);
  await poll.getByRole('radio', { name: 'Graz' }).check();
  await poll.getByRole('button', { name: 'Vote' }).click();
  await expect(poll.getByRole('status')).toContainText('You voted for Graz.');
  await expect(poll.getByRole('status')).toContainText('1 person voted.');
  await expect(poll.getByText('1 of 1 votes, 100%', { exact: true })).toBeVisible();
  await expect(poll.getByText('Chosen by Ada')).toBeVisible();
  await expectAccessible(page);
});
